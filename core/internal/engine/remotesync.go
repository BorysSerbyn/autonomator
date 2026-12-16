package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const fetchDelay = time.Second

var rowQueries = []struct {
	key, command string
	args         map[string]any
}{
	{"automations", "automations list", nil},
	{"streams", "streams list", nil},
}

type remoteKeeper struct {
	layout     Layout
	fetchDelay time.Duration
	mu         sync.Mutex
	kept       map[string]*keptRemote
	swept      bool
	changed    func()
	change     func(StateChange) error
	published  string
}

type keptRemote struct {
	name       string
	cfg        config.RemoteCore
	otherApps  bool
	cancel     context.CancelFunc
	done       chan struct{}
	fetch      chan struct{}
	cache      RemoteCache
	client     *remote.Client
	needStatus bool
	lastSeen   time.Time
}

func newRemoteKeeper(layout Layout) *remoteKeeper {
	return &remoteKeeper{layout: layout, fetchDelay: fetchDelay, kept: map[string]*keptRemote{}}
}

func (k *remoteKeeper) sweep(remotes map[string]config.RemoteCore) {
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(k.layout.RemoteCache("x")), "*"))
	for _, f := range files {
		name, _, _ := strings.Cut(filepath.Base(f), ".")
		if _, ok := remotes[name]; !ok {
			k.forget(name)
		}
	}
	k.swept = true
}

func (k *remoteKeeper) sync(ctx context.Context, remotes map[string]config.RemoteCore, otherApps bool) {
	if !k.swept {
		k.sweep(remotes)
	}
	for name, r := range k.kept {
		if cfg, ok := remotes[name]; ok && cfg == r.cfg && otherApps == r.otherApps {
			continue
		}
		r.cancel()
		<-r.done
		k.mu.Lock()
		delete(k.kept, name)
		k.mu.Unlock()
		if _, ok := remotes[name]; !ok {
			k.forget(name)
		}
	}
	for name, cfg := range remotes {
		if _, ok := k.kept[name]; !ok {
			k.start(ctx, name, cfg, otherApps)
		}
	}
	k.mu.Lock()
	k.publish()
	k.mu.Unlock()
}

func (k *remoteKeeper) forget(name string) {
	_ = os.Remove(k.layout.RemoteCache(name))
	if err := k.change(&remoteForgotten{Name: name}); err != nil {
		logf("remote %s: %v", name, err)
	}
}

type mirrored struct {
	Remote        string
	Notifications []notifications.Notification
	At            time.Time
}

func (c *mirrored) Apply(a *App) error {
	return a.Layout.changeNotes(c.Remote, func(f *notifications.File) error {
		f.Upsert(c.Notifications, notificationKeep(a.Layout), c.At)
		return nil
	})
}

type remoteForgotten struct{ Name string }

func (c *remoteForgotten) Apply(a *App) error {
	return atomicfile.Forget(a.Layout.State(), notesKey+c.Name)
}

func (k *remoteKeeper) stop() {
	for _, r := range k.kept {
		r.cancel()
		<-r.done
	}
}

func (k *remoteKeeper) start(ctx context.Context, name string, cfg config.RemoteCore, otherApps bool) {
	ctx, cancel := context.WithCancel(ctx)
	r := &keptRemote{name: name, cfg: cfg, otherApps: otherApps, cancel: cancel, done: make(chan struct{}), fetch: make(chan struct{}, 1)}
	if b, err := os.ReadFile(k.layout.RemoteCache(name)); err == nil {
		_ = json.Unmarshal(b, &r.cache)
	}
	r.cache.Name, r.cache.Destination, r.cache.Command = name, cfg.Destination, cfg.Command
	k.mu.Lock()
	k.kept[name] = r
	k.mu.Unlock()
	link := remote.NewLink(RemoteTransport(cfg, true), otherApps,
		func(s remote.LinkState) { k.linked(r, s) },
		func(m remote.Message) { k.heard(r, m) })
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); link.Run(ctx) }()
	go func() { defer wg.Done(); k.fetchLoop(ctx, r) }()
	go func() { wg.Wait(); close(r.done) }()
}

func (k *remoteKeeper) linked(r *keptRemote, s remote.LinkState) {
	now, state := time.Now(), runstatus.RemoteState(s.State)
	if k.update(r, func(c *RemoteCache) {
		if c.State != state {
			c.Since = now
		}
		c.State, c.Problem, r.client = state, s.Problem, s.Client
		if s.Hello != nil {
			c.Hello, c.App, c.Version = s.Hello, otherApp(*s.Hello), s.Hello.Version
		}
		if state == runstatus.RemoteConnected {
			c.SchedulerAlive, r.lastSeen, r.needStatus = s.Hello.SchedulerAlive, now, true
		}
	}) {
		logf("remote %s: %s %s", r.name, state, s.Problem)
	}
	if state == runstatus.RemoteConnected {
		requestFetch(r)
	}
}

func (k *remoteKeeper) heard(r *keptRemote, m remote.Message) {
	k.mu.Lock()
	r.lastSeen = time.Now()
	k.mu.Unlock()
	switch {
	case m.Type == "replay":
		k.keep(r, m.Replay, true)
	case m.Type == "status" && m.Status != nil:
		k.update(r, func(c *RemoteCache) { setStatus(c, m.Status) })
		requestFetch(r)
	case m.Type == "scheduler" && m.SchedulerAlive != nil:
		k.update(r, func(c *RemoteCache) { c.SchedulerAlive = *m.SchedulerAlive })
	case m.Type == "notification" && m.Notification != nil:
		k.keep(r, []notifications.Notification{*m.Notification}, false)
	}
}

func (k *remoteKeeper) keep(r *keptRemote, list []notifications.Notification, replayed bool) {
	now := time.Now()
	for i := range list {
		list[i].DeliveredAt = nil
		if replayed {
			list[i].DeliveredAt = &now
		}
	}
	f, err := k.layout.notes(r.name)
	if err != nil {
		logf("remote %s: notifications: %v", r.name, err)
		return
	}
	changed := f.Upsert(list, notificationKeep(k.layout), now)
	if changed {
		if err := k.change(&mirrored{Remote: r.name, Notifications: list, At: now}); err != nil {
			logf("remote %s: notifications: %v", r.name, err)
			return
		}
	}
	count, waiting := len(f.Notifications), len(f.Waiting())
	k.mu.Lock()
	same := !changed && r.cache.Notifications == count && r.cache.NotificationsWaiting == waiting
	k.mu.Unlock()
	if same {
		return
	}
	k.update(r, func(c *RemoteCache) {
		c.NotificationsRevision++
		c.Notifications, c.NotificationsWaiting = count, waiting
	})
}

func setStatus(c *RemoteCache, s *runstatus.Status) {
	c.Status, c.Health, c.Reasons, c.Busy = s, s.Health, s.Reasons, s.Busy
}

func requestFetch(r *keptRemote) {
	select {
	case r.fetch <- struct{}{}:
	default:
	}
}

func (k *remoteKeeper) fetchLoop(ctx context.Context, r *keptRemote) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.fetch:
		}
		if !sysenv.Wait(ctx, k.fetchDelay) {
			return
		}
		select {
		case <-r.fetch:
		default:
		}
		k.refresh(ctx, r)
	}
}

func (k *remoteKeeper) refresh(ctx context.Context, r *keptRemote) {
	k.mu.Lock()
	c, needStatus := r.client, r.needStatus
	k.mu.Unlock()
	if c == nil {
		return
	}
	var failed []string
	var status *runstatus.Status
	if needStatus {
		if err := ask(ctx, c, "status", nil, &status); err != nil {
			failed = append(failed, err.Error())
		}
	}
	rows := map[string]json.RawMessage{}
	for _, q := range rowQueries {
		var out json.RawMessage
		if err := ask(ctx, c, q.command, q.args, &out); err != nil {
			failed = append(failed, err.Error())
			continue
		}
		rows[q.key] = out
	}
	if ctx.Err() != nil {
		return
	}
	problem := ""
	if len(failed) > 0 {
		problem = "it didn't answer all the scheduler asks: " + strings.Join(failed, "; ")
		logf("remote %s: %s", r.name, problem)
	}
	k.update(r, func(cache *RemoteCache) {
		if r.client != c {
			return
		}
		if status != nil {
			setStatus(cache, status)
			r.needStatus = false
		}
		cache.Problem = problem
		merged := maps.Clone(cache.Rows)
		if merged == nil {
			merged = map[string]json.RawMessage{}
		}
		maps.Copy(merged, rows)
		was, _ := json.Marshal(cache.Rows)
		if is, _ := json.Marshal(merged); !bytes.Equal(was, is) {
			cache.Rows = merged
			cache.RowsRevision++
		}
	})
}

func ask(ctx context.Context, c *remote.Client, command string, args map[string]any, out any) error {
	res, err := c.Do(ctx, command, args)
	if err == nil {
		err = res.Err()
	}
	if err != nil {
		return fmt.Errorf("%s failed: %w", command, err)
	}
	return json.Unmarshal(res.Output, out)
}

func (k *remoteKeeper) update(r *keptRemote, change func(*RemoteCache)) (stateChanged bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	was := r.cache.Remote
	change(&r.cache)
	if !r.lastSeen.IsZero() {
		seen := r.lastSeen
		r.cache.LastSeen = &seen
	}
	if err := atomicfile.WriteJSON(k.layout.RemoteCache(r.name), r.cache); err != nil {
		logf("remote %s: %v", r.name, err)
	}
	k.publish()
	return was.State != r.cache.State || was.SchedulerAlive != r.cache.SchedulerAlive
}

func (k *remoteKeeper) list() []runstatus.Remote {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.listed()
}

func (k *remoteKeeper) listed() []runstatus.Remote {
	var list []runstatus.Remote
	for _, r := range k.kept {
		if r.cache.State != "" {
			list = append(list, runstatus.Normalized(r.cache.Remote))
		}
	}
	slices.SortFunc(list, func(x, y runstatus.Remote) int { return strings.Compare(x.Name, y.Name) })
	return list
}

func (k *remoteKeeper) publish() {
	is, _ := json.Marshal(k.listed())
	if changed := string(is) != k.published; changed && k.changed != nil {
		k.changed()
	}
	k.published = string(is)
}

func recordAgentProblem(l Layout) {
	path := l.SSHAgentProblem()
	if p := remote.AgentProblem(); p != "" {
		if err := atomicfile.Write(path, []byte("in the scheduler, "+p)); err != nil {
			logf("ssh agent: %v", err)
		}
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		logf("ssh agent: %v", err)
	}
}

func (a *App) AgentProblem() string {
	b, _ := os.ReadFile(a.Layout.SSHAgentProblem())
	return string(b)
}
