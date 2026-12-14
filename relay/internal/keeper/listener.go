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
	Started     bool           `json:"started"`
	Seen        []string       `json:"seen,omitempty"`
	Count       int            `json:"count"`
	Outbox      []push.Message `json:"outbox,omitempty"`
	Unreachable bool           `json:"unreachable,omitempty"`
}

const maxSeen = 200

type listener struct {
	path     string
	notified notified
	window   chan struct{}
	ready    chan struct{}
	stop     func() bool
	waiting  int
}

func newListener(paths config.Paths, name string) listener {
	l := listener{path: paths.Notified(name), window: make(chan struct{}, 1), ready: make(chan struct{}, 1)}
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
	k.mu.Lock()
	defer k.mu.Unlock()
	seen := map[string]bool{}
	for _, id := range kc.notified.Seen {
		seen[id] = true
	}
	var fresh []wire.Notification
	for _, n := range w.Notifications {
		if n.ID != "" && !seen[n.ID] {
			seen[n.ID] = true
			fresh = append(fresh, n)
		}
	}
	if kc.notified.Started {
		for _, n := range fresh {
			if n.Source == "system" {
				k.enqueue(kc, message(kc.core.Name, n))
			}
		}
		if missed := w.Count - kc.notified.Count - len(fresh); missed > 0 {
			k.enqueue(kc, more(kc.core.Name, missed))
		}
	} else {
		log.Printf("core %s: notifications from now on (%d before ignored)", kc.core.Name, len(w.Notifications))
	}
	was := kc.notified
	kc.notified.Started, kc.notified.Count, kc.notified.Seen = true, w.Count, remember(w.Notifications, was.Seen)
	if len(fresh) > 0 || !was.Started || was.Count != w.Count || !slices.Equal(was.Seen, kc.notified.Seen) {
		k.saveNotified(kc)
	}
}

func remember(window []wire.Notification, before []string) []string {
	var ids []string
	for _, n := range slices.Backward(window) {
		if n.ID != "" && !slices.Contains(ids, n.ID) {
			ids = append(ids, n.ID)
		}
	}
	for _, id := range before {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids[:min(len(ids), maxSeen)]
}

func more(core string, missed int) push.Message {
	title := fmt.Sprintf("%d more notifications from %s", missed, core)
	if missed == 1 {
		title = "1 more notification from " + core
	}
	return push.Message{ID: push.NewID(time.Now()), Core: core, Title: title,
		Body: "More came than the relay could see at once: the core lists them all.", Path: corePath(core), Tags: []string{core}}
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
	kc.notified.Outbox = append(kc.notified.Outbox, m)
	signal(kc.ready)
}

func (k *Keeper) saveNotified(kc *kept) {
	b, _ := json.Marshal(kc.notified)
	if err := config.WriteFile(kc.path, b, 0o600); err != nil {
		log.Printf("core %s: %v", kc.core.Name, err)
	}
}

func (k *Keeper) deliver(ctx context.Context, kc *kept) {
	for {
		k.mu.Lock()
		pending := len(kc.notified.Outbox) > 0
		var m push.Message
		if pending {
			m = kc.notified.Outbox[0]
		}
		k.mu.Unlock()
		if !pending {
			select {
			case <-ctx.Done():
				return
			case <-kc.ready:
			}
			continue
		}
		if k.Notify != nil {
			k.Notify(ctx, m)
		}
		if ctx.Err() != nil {
			return
		}
		k.mu.Lock()
		kc.notified.Outbox = slices.Delete(kc.notified.Outbox, 0, 1)
		k.saveNotified(kc)
		k.mu.Unlock()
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
	k.enqueue(kc, push.Message{ID: push.NewID(time.Now()), Core: kc.core.Name, Title: kc.core.Name + " unreachable",
		Body: strings.TrimSpace("The relay hasn't reached it for " + words(k.Grace) + ".\n" + session.Brief(kc.core.Problem)), Path: corePath(kc.core.Name), Tags: []string{kc.core.Name}})
	k.saveNotified(kc)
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
	k.enqueue(kc, push.Message{ID: push.NewID(time.Now()), Core: kc.core.Name, Title: kc.core.Name + " reconnected",
		Body: "The relay reaches it again.", Path: corePath(kc.core.Name), Tags: []string{kc.core.Name}})
	k.saveNotified(kc)
}
