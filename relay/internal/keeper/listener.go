package keeper

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type notified struct {
	Started     bool     `json:"started"`
	Last        string   `json:"last,omitempty"`
	Same        []string `json:"same,omitempty"`
	Unreachable bool     `json:"unreachable,omitempty"`
}

type listener struct {
	path     string
	notified notified
	window   chan struct{}
	outbox   chan push.Message
	stop     func() bool
	waiting  int
}

func newListener(paths config.Paths, name string) listener {
	l := listener{path: paths.Notified(name), window: make(chan struct{}, 1), outbox: make(chan push.Message, 64)}
	if b, err := os.ReadFile(l.path); err == nil {
		_ = json.Unmarshal(b, &l.notified)
	}
	return l
}

func later(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }

func words(d time.Duration) string {
	switch {
	case d >= time.Minute && d%time.Minute == 0 && d != time.Minute:
		return fmt.Sprintf("%d minutes", d/time.Minute)
	case d == time.Minute:
		return "a minute"
	}
	return d.String()
}

func stamp(id string) string {
	at, _, _ := strings.Cut(id, "-")
	return at
}

func (n *notified) fresh(id string) bool {
	return stamp(id) > stamp(n.Last) || stamp(id) == stamp(n.Last) && !slices.Contains(n.Same, id)
}

func (n *notified) saw(id string) {
	switch {
	case stamp(id) > stamp(n.Last):
		n.Last, n.Same = id, []string{id}
	case stamp(id) == stamp(n.Last) && !slices.Contains(n.Same, id):
		n.Same = append(n.Same, id)
		n.Last = max(n.Last, id)
	}
}

func (k *Keeper) listen(ctx context.Context, kc *kept) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-kc.window:
		}
		k.mu.Lock()
		c := kc.client
		k.mu.Unlock()
		if c == nil {
			continue
		}
		var w wire.Window
		if err := c.Do(ctx, wire.WindowCommand, nil, &w); err != nil {
			if ctx.Err() == nil {
				log.Printf("core %s: notifications: %v", kc.core.Name, err)
			}
			continue
		}
		k.heardWindow(kc, w)
	}
}

func (k *Keeper) heardWindow(kc *kept, w wire.Window) {
	list := slices.DeleteFunc(slices.Clone(w.Notifications), func(n wire.Notification) bool { return n.Source != "system" || n.ID == "" })
	slices.SortFunc(list, func(a, b wire.Notification) int { return strings.Compare(a.ID, b.ID) })
	k.mu.Lock()
	defer k.mu.Unlock()
	was := kc.notified
	was.Same = slices.Clone(was.Same)
	first := !kc.notified.Started
	kc.notified.Started = true
	for _, n := range list {
		if !kc.notified.fresh(n.ID) {
			continue
		}
		kc.notified.saw(n.ID)
		if !first {
			k.enqueue(kc, message(kc.core.Name, n))
		}
	}
	if first {
		log.Printf("core %s: notifications from now on (%d before ignored)", kc.core.Name, len(list))
	}
	if was.Started != kc.notified.Started || was.Last != kc.notified.Last || !slices.Equal(was.Same, kc.notified.Same) {
		k.saveNotified(kc)
	}
}

func message(core string, n wire.Notification) push.Message {
	path := corePath(core)
	switch {
	case n.Run != "":
		segments := strings.Split(n.Run, "/")
		for i, s := range segments {
			segments[i] = url.PathEscape(s)
		}
		path += "/runs/" + strings.Join(segments, "/")
	case n.Hook != "":
		path += "/automations/" + url.PathEscape(n.Hook)
	}
	tags := []string{core}
	if n.Hook != "" {
		tags = append(tags, n.Hook)
	}
	return push.Message{ID: n.ID, Core: core, Title: core + ": " + n.Title, Body: n.Body, Path: path, Tags: tags, Urgent: n.Urgent}
}

func corePath(core string) string { return "/cores/" + url.PathEscape(core) }

func (k *Keeper) enqueue(kc *kept, m push.Message) {
	select {
	case kc.outbox <- m:
	default:
		log.Printf("core %s: too many notifications at once: %q not pushed", kc.core.Name, m.Title)
	}
}

func (k *Keeper) saveNotified(kc *kept) {
	b, _ := json.Marshal(kc.notified)
	if err := config.WriteFile(kc.path, b, 0o600); err != nil {
		log.Printf("core %s: %v", kc.core.Name, err)
	}
}

func (k *Keeper) deliver(ctx context.Context, kc *kept) {
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-kc.outbox:
			if k.Notify != nil {
				k.Notify(ctx, m)
			}
		}
	}
}

func (k *Keeper) down(kc *kept) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if kc.notified.Unreachable || kc.stop != nil {
		return
	}
	kc.waiting++
	waiting := kc.waiting
	kc.stop = k.Later(k.Grace, func() { k.stillDown(kc, waiting) })
}

func (k *Keeper) stillDown(kc *kept, waiting int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if waiting != kc.waiting || kc.stop == nil {
		return
	}
	kc.stop = nil
	if kc.core.State != session.Unreachable {
		return
	}
	kc.notified.Unreachable = true
	k.saveNotified(kc)
	k.enqueue(kc, push.Message{ID: push.NewID(time.Now()), Core: kc.core.Name, Title: kc.core.Name + " unreachable",
		Body: strings.TrimSpace("The relay hasn't reached it for " + words(k.Grace) + ".\n" + session.Brief(kc.core.Problem)), Path: corePath(kc.core.Name), Tags: []string{kc.core.Name}})
}

func (k *Keeper) up(kc *kept) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if kc.stop != nil {
		kc.stop()
		kc.stop = nil
		kc.waiting++
	}
	if !kc.notified.Unreachable {
		return
	}
	kc.notified.Unreachable = false
	k.saveNotified(kc)
	k.enqueue(kc, push.Message{ID: push.NewID(time.Now()), Core: kc.core.Name, Title: kc.core.Name + " reconnected",
		Body: "The relay reaches it again.", Path: corePath(kc.core.Name), Tags: []string{kc.core.Name}})
}
