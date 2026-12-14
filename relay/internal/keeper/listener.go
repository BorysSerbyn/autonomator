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

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type notified struct {
	Started     bool           `json:"started"`
	Seen        []string       `json:"seen,omitempty"`
	Outbox      []push.Message `json:"outbox,omitempty"`
	Unreachable bool           `json:"unreachable,omitempty"`
}

const missedPushed = 10

type listener struct {
	path      string
	notified  notified
	ready     chan struct{}
	stop      func() bool
	waiting   int
	replaying bool
	replayed  []string
	missed    []wire.Notification
}

func newListener(paths config.Paths, name string) listener {
	l := listener{path: paths.Notified(name), ready: make(chan struct{}, 1)}
	if b, err := os.ReadFile(l.path); err == nil {
		_ = json.Unmarshal(b, &l.notified)
		var windowed struct {
			Count *int `json:"count"`
		}
		if json.Unmarshal(b, &windowed) == nil && windowed.Count != nil {
			l.notified.Started = false
		}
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

func (k *Keeper) heardNotification(kc *kept, n wire.Notification, replayed bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	seen := slices.Contains(kc.notified.Seen, n.ID)
	if replayed && !kc.replaying {
		if !seen && n.ID != "" {
			kc.notified.Seen = append(kc.notified.Seen, n.ID)
			k.saveNotified(kc)
		}
		return
	}
	if replayed {
		kc.replayed = append(kc.replayed, n.ID)
		if !seen && n.Source == "system" {
			kc.missed = append(kc.missed, n)
		}
		return
	}
	if seen || n.ID == "" {
		return
	}
	kc.notified.Seen = append(kc.notified.Seen, n.ID)
	if n.Source == "system" {
		k.enqueue(kc, message(kc.core.Name, n))
	}
	k.saveNotified(kc)
}

func (k *Keeper) replayEnded(kc *kept) {
	if !kc.replaying {
		return
	}
	kc.replaying = false
	if kc.notified.Started {
		missed := slices.SortedFunc(slices.Values(kc.missed), func(a, b wire.Notification) int { return b.At.Compare(a.At) })
		for _, n := range missed[:min(len(missed), missedPushed)] {
			k.enqueue(kc, message(kc.core.Name, n))
		}
		if rest := len(missed) - missedPushed; rest > 0 {
			k.enqueue(kc, more(kc.core.Name, rest))
		}
	} else {
		log.Printf("core %s: notifications from now on (%d before ignored)", kc.core.Name, len(kc.replayed))
	}
	kc.notified.Started = true
	if len(kc.replayed) > 0 {
		kc.notified.Seen = kc.replayed
	}
	kc.replayed, kc.missed = nil, nil
	k.saveNotified(kc)
}

func more(core string, missed int) push.Message {
	title := fmt.Sprintf("%d more notifications from %s", missed, core)
	if missed == 1 {
		title = "1 more notification from " + core
	}
	return push.Message{ID: push.NewID(time.Now()), Core: core, Title: title,
		Body: "More came while the relay couldn't see them: the core lists them all.", Path: corePath(core), Tags: []string{core}}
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
		if k.Notify != nil && !k.Notify(ctx, m) {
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
	if kc.core.State != serve.Unreachable {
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
