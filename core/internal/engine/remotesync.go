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
	needNotes  bool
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
	notes, shown := k.layout.RemoteNotifications(name), k.layout.RemoteShown(name)
	for _, f := range []string{k.layout.RemoteCache(name), notes, notes + ".lock", shown, shown + ".lock"} {
		_ = os.Remove(f)
	}
}

func (k *remoteKeeper) stop() {
	for _, r := range k.kept {
		r.cancel()
		<-r.done
		k.update(r, k.dropNotes)
	}
}

func (k *remoteKeeper) start(ctx context.Context, name string, cfg config.RemoteCore, otherApps bool) {
	ctx, cancel := context.WithCancel(ctx)
	r := &keptRemote{name: name, cfg: cfg, otherApps: otherApps, cancel: cancel, done: make(chan struct{}), fetch: make(chan struct{}, 1)}
	if b, err := os.ReadFile(k.layout.RemoteCache(name)); err == nil {
		_ = json.Unmarshal(b, &r.cache)
	}
	r.cache.Name, r.cache.Destination, r.cache.Command = name, cfg.Destination, cfg.Command
	_ = os.Remove(k.layout.RemoteNotifications(name))
	r.cache.Notifications, r.cache.NotificationsWaiting = 0, 0
	k.mu.Lock()
	k.kept[name] = r
	k.mu.Unlock()
	link := remote.NewLink(RemoteTransport(cfg), otherApps,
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
			c.SchedulerAlive, r.lastSeen, r.needStatus, r.needNotes = s.Hello.SchedulerAlive, now, true, true
		} else {
			k.dropNotes(c)
		}
	}) {
		logf("remote %s: %s %s", r.name, state, s.Problem)
	}
	if state == runstatus.RemoteConnected {
		_ = os.Remove(k.layout.RemoteShown(r.name))
		requestFetch(r)
	}
}

func (k *remoteKeeper) heard(r *keptRemote, m remote.Message) {
	k.mu.Lock()
	r.lastSeen = time.Now()
	k.mu.Unlock()
	switch {
	case m.Type == "status" && m.Status != nil:
		k.update(r, func(c *RemoteCache) { setStatus(c, m.Status) })
		requestFetch(r)
	case m.Type == "scheduler" && m.SchedulerAlive != nil:
		k.update(r, func(c *RemoteCache) { c.SchedulerAlive = *m.SchedulerAlive })
	case m.Type == "notification":
		k.mu.Lock()
		r.needNotes = true
		k.mu.Unlock()
		requestFetch(r)
	}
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
	c, needStatus, needNotes := r.client, r.needStatus, r.needNotes && (r.cache.Hello == nil || !r.cache.Hello.ReadOnly)
	r.needNotes = false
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
	var window *notifications.Window
	if needNotes {
		window = &notifications.Window{}
		if err := ask(ctx, c, remote.WindowCommand, nil, window); err != nil {
			failed, window = append(failed, err.Error()), nil
		}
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
		switch {
		case window != nil:
			k.keepNotes(cache, *window)
		case needNotes:
			k.dropNotes(cache)
			r.needNotes = true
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

func (k *remoteKeeper) keepNotes(c *RemoteCache, w notifications.Window) {
	path := k.layout.RemoteNotifications(c.Name)
	b, _ := json.Marshal(w)
	if was, err := os.ReadFile(path); err == nil && bytes.Equal(was, b) {
		return
	}
	if err := atomicfile.Write(path, b); err != nil {
		logf("remote %s: notifications: %v", c.Name, err)
		k.dropNotes(c)
		return
	}
	c.NotificationsRevision++
	c.Notifications, c.NotificationsWaiting = w.Count, w.Waiting
}

func (k *remoteKeeper) dropNotes(c *RemoteCache) {
	if err := os.Remove(k.layout.RemoteNotifications(c.Name)); err == nil {
		c.NotificationsRevision++
	}
	c.Notifications, c.NotificationsWaiting = 0, 0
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

func (k *remoteKeeper) publish() {
	list := make([]runstatus.Remote, 0, len(k.kept))
	for _, r := range k.kept {
		if r.cache.State != "" {
			list = append(list, r.cache.Remote)
		}
	}
	if err := runstatus.SetRemotes(k.layout.RunStatus(), list, time.Now()); err != nil {
		logf("run status: remotes: %v", err)
	}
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
