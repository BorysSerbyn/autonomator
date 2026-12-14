package keeper

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type Core struct {
	Name     string          `json:"name"`
	State    string          `json:"state"`
	Since    time.Time       `json:"since"`
	LastSeen *time.Time      `json:"lastSeen,omitempty"`
	Problem  string          `json:"problem,omitempty"`
	Hello    *serve.Hello    `json:"hello,omitempty"`
	Status   *wire.RunStatus `json:"status,omitempty"`
	Hooks    []wire.HookView `json:"routines,omitempty"`
}

type kept struct {
	core       Core
	client     *wire.Client
	needStatus bool
	heardAt    time.Time
	fetch      chan struct{}
	link       *serve.Link[wire.RunStatus, wire.Notification]
	listener
}

type Keeper struct {
	paths      config.Paths
	FetchDelay time.Duration
	Backoff    time.Duration
	Notify     func(context.Context, push.Message) bool
	Grace      time.Duration
	Later      func(time.Duration, func()) (stop func() bool)
	mu         sync.Mutex
	cores      map[string]*kept
	changed    func(Core)
}

func New(paths config.Paths, remotes map[string]config.Remote, transport func(config.Remote) serve.Transport, changed func(Core)) *Keeper {
	k := &Keeper{paths: paths, FetchDelay: time.Second, Grace: 2 * time.Minute, Later: later, cores: map[string]*kept{}, changed: changed}
	for name, r := range remotes {
		c := Load(paths, name)
		if c.State != serve.Incompatible {
			c.State, c.Problem, c.Since = serve.Unreachable, "not connected since the relay started", time.Now()
		}
		kc := &kept{core: c, fetch: make(chan struct{}, 1), listener: newListener(paths, name)}
		kc.link = session.NewLink(transport(r), func(s wire.LinkState) { k.linked(kc, s) }, func(m wire.Message) { k.heard(kc, m) })
		k.cores[name] = kc
	}
	return k
}

func Load(paths config.Paths, name string) Core {
	c := Core{Name: name}
	if b, err := os.ReadFile(paths.Kept(name)); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.Hello == nil || c.Hello.Protocol != serve.Protocol {
		c.Status, c.Hooks = nil, nil
	}
	c.Name = name
	return c
}

func Forget(paths config.Paths, name string) error {
	for _, path := range []string{paths.Kept(name), paths.Notified(name)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (k *Keeper) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, kc := range k.cores {
		if k.Backoff > 0 {
			kc.link.MinBackoff, kc.link.MaxBackoff = k.Backoff, k.Backoff
		}
		wg.Go(func() { kc.link.Run(ctx) })
		wg.Go(func() { k.fetchLoop(ctx, kc) })
		wg.Go(func() { k.deliver(ctx, kc) })
	}
	wg.Wait()
	for _, kc := range k.cores {
		k.mu.Lock()
		if kc.stop != nil {
			kc.stop()
			kc.stop = nil
		}
		k.mu.Unlock()
	}
}

func (k *Keeper) Cores() []Core {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([]Core, 0, len(k.cores))
	for _, kc := range k.cores {
		out = append(out, kc.core)
	}
	slices.SortFunc(out, func(a, b Core) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func (k *Keeper) Core(name string) (Core, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	kc, ok := k.cores[name]
	if !ok {
		return Core{}, false
	}
	return kc.core, true
}

var ErrNoCore = errors.New("no such core")

func (k *Keeper) Ask(ctx context.Context, name, command string, args map[string]any, out any) error {
	k.mu.Lock()
	kc, ok := k.cores[name]
	var c *wire.Client
	if ok {
		c = kc.client
	}
	k.mu.Unlock()
	switch {
	case !ok:
		return ErrNoCore
	case c == nil:
		return serve.ErrUnreachable
	}
	return session.Ask(ctx, c, command, args, out)
}

func (k *Keeper) linked(kc *kept, s wire.LinkState) {
	now := time.Now()
	k.update(kc, func(c *Core) {
		switch {
		case s.State == serve.Connected:
			c.LastSeen, kc.heardAt = &now, now
			kc.replaying, kc.replayed, kc.missed = true, nil, nil
		case c.State == serve.Connected:
			seen := kc.heardAt
			c.LastSeen = &seen
		}
		if c.State != s.State {
			c.Since = now
		}
		c.State, c.Problem, kc.client, kc.needStatus = s.State, s.Problem, s.Client, true
		if s.Hello != nil {
			h := *s.Hello
			c.Hello = &h
		}
	})
	if s.State != serve.Connected {
		log.Printf("core %s: %s: %s", kc.core.Name, s.State, s.Problem)
		if s.State == serve.Unreachable {
			k.down(kc)
		}
		return
	}
	log.Printf("core %s: connected (%s %s)", kc.core.Name, s.Hello.App, s.Hello.Version)
	requestFetch(kc)
	k.up(kc)
}

func (k *Keeper) heard(kc *kept, m wire.Message) {
	k.mu.Lock()
	kc.heardAt = time.Now()
	if m.Type != "notification" || !m.Replayed {
		k.replayEnded(kc)
	}
	k.mu.Unlock()
	switch {
	case m.Type == "status" && m.Status != nil:
		k.update(kc, func(c *Core) { c.Status, kc.needStatus = m.Status, false })
		requestFetch(kc)
	case m.Type == "notification" && m.Notification != nil:
		k.heardNotification(kc, *m.Notification, m.Replayed)
	case m.Type == "scheduler" && m.SchedulerAlive != nil:
		k.update(kc, func(c *Core) {
			if c.Hello != nil {
				h := *c.Hello
				h.SchedulerAlive = *m.SchedulerAlive
				c.Hello = &h
			}
		})
	}
}

func requestFetch(kc *kept) { signal(kc.fetch) }

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (k *Keeper) fetchLoop(ctx context.Context, kc *kept) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-kc.fetch:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(k.FetchDelay):
		}
		select {
		case <-kc.fetch:
		default:
		}
		k.refresh(ctx, kc)
	}
}

func (k *Keeper) refresh(ctx context.Context, kc *kept) {
	k.mu.Lock()
	c, needStatus := kc.client, kc.needStatus
	k.mu.Unlock()
	if c == nil {
		return
	}
	var status *wire.RunStatus
	var hooks []wire.HookView
	var err error
	if needStatus {
		err = session.Ask(ctx, c, "status", nil, &status)
	}
	err = errors.Join(err, session.Ask(ctx, c, "automations list", nil, &hooks))
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Printf("core %s: %v", kc.core.Name, err)
	}
	k.update(kc, func(core *Core) {
		if kc.client != c || err != nil {
			return
		}
		if status != nil {
			core.Status, kc.needStatus = status, false
		}
		core.Hooks = hooks
	})
}

func (k *Keeper) update(kc *kept, change func(*Core)) {
	k.mu.Lock()
	was, _ := json.Marshal(kc.core)
	change(&kc.core)
	is, _ := json.Marshal(kc.core)
	c := kc.core
	if string(was) == string(is) {
		k.mu.Unlock()
		return
	}
	err := config.WriteFile(k.paths.Kept(c.Name), is, 0o600)
	k.mu.Unlock()
	if err != nil {
		log.Printf("core %s: %v", c.Name, err)
	}
	if k.changed != nil {
		k.changed(c)
	}
}
