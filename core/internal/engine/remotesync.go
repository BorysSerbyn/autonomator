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
)

const fetchDelay = time.Second

var rowQueries = []struct {
	key, command string
	args         map[string]any
}{
	{"routines", "routines list", map[string]any{"kind": "all"}},
	{"hooks", "hooks list", nil},
	{"watchers", "watchers list", nil},
}

type remoteKeeper struct {
	layout Layout
	mu     sync.Mutex
	kept   map[string]*keptRemote
	swept  bool
}

type keptRemote struct {
	name       string
	cfg        config.RemoteCore
	cancel     context.CancelFunc
	done       chan struct{}
	fetch      chan struct{}
	cache      RemoteCache
	client     *remote.Client
	needStatus bool
	lastSeen   time.Time
	started    time.Time
	catchUp    bool
}

func newRemoteKeeper(layout Layout) *remoteKeeper {
	return &remoteKeeper{layout: layout, kept: map[string]*keptRemote{}}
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

func (k *remoteKeeper) sync(ctx context.Context, remotes map[string]config.RemoteCore) {
	if !k.swept {
		k.sweep(remotes)
	}
	for name, r := range k.kept {
		if cfg, ok := remotes[name]; ok && cfg == r.cfg {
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
			k.start(ctx, name, cfg)
		}
	}
	k.mu.Lock()
	k.publish()
	k.mu.Unlock()
}

func (k *remoteKeeper) forget(name string) {
	for _, f := range []string{k.layout.RemoteCache(name), k.layout.RemoteNotifications(name), k.layout.RemoteNotifications(name) + ".lock"} {
		_ = os.Remove(f)
	}
}

func (k *remoteKeeper) stop() {
	for _, r := range k.kept {
		r.cancel()
		<-r.done
	}
}

func (k *remoteKeeper) start(ctx context.Context, name string, cfg config.RemoteCore) {
	ctx, cancel := context.WithCancel(ctx)
	r := &keptRemote{name: name, cfg: cfg, cancel: cancel, done: make(chan struct{}), fetch: make(chan struct{}, 1)}
	if b, err := os.ReadFile(k.layout.RemoteCache(name)); err == nil {
		_ = json.Unmarshal(b, &r.cache)
	}
	r.cache.Name = name
	k.mu.Lock()
	k.kept[name] = r
	k.mu.Unlock()
	link := remote.NewLink(RemoteTransport(cfg),
		func(s remote.LinkState) { k.linked(r, s) },
		func(m remote.Message) { k.heard(r, m) })
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); link.Run(ctx) }()
	go func() { defer wg.Done(); k.fetchLoop(ctx, r) }()
	go func() { wg.Wait(); close(r.done) }()
}

func (k *remoteKeeper) linked(r *keptRemote, s remote.LinkState) {
	now := time.Now()
	if k.update(r, func(c *RemoteCache) {
		if c.State != s.State {
			c.Since = now
		}
		c.State, c.Problem, r.client = s.State, s.Problem, s.Client
		if s.Hello != nil {
			c.Hello = s.Hello
		}
		if s.State == runstatus.RemoteConnected {
			c.SchedulerAlive, r.lastSeen, r.needStatus, r.started, r.catchUp = s.Hello.SchedulerAlive, now, true, s.Hello.StartedAt, true
		}
	}) {
		logf("remote %s: %s %s", r.name, s.State, s.Problem)
	}
	if s.State == runstatus.RemoteConnected {
		requestFetch(r)
	}
}

func (k *remoteKeeper) heard(r *keptRemote, m remote.Message) {
	k.mu.Lock()
	r.lastSeen = time.Now()
	k.mu.Unlock()
	switch {
	case m.Type == "status" && m.Status != nil:
		var gone []string
		k.update(r, func(c *RemoteCache) {
			gone = acknowledgedSince(c.Status, m.Status)
			setStatus(c, m.Status)
		})
		if len(gone) > 0 {
			k.notifications(r, func(path string, keep notifications.Keep, now time.Time) (bool, error) {
				return notifications.Settle(path, gone, keep, now)
			})
		}
		requestFetch(r)
	case m.Type == "scheduler" && m.SchedulerAlive != nil:
		k.update(r, func(c *RemoteCache) { c.SchedulerAlive = *m.SchedulerAlive })
	case m.Type == "notification" && m.Notification != nil:
		k.notifications(r, func(path string, keep notifications.Keep, now time.Time) (bool, error) {
			return notifications.Import(path, []notifications.Notification{*m.Notification}, time.Time{}, keep, now)
		})
	}
}

func acknowledgedSince(was, is *runstatus.Status) []string {
	if was == nil {
		return nil
	}
	var gone []string
	for _, w := range was.Waiting {
		if !slices.ContainsFunc(is.Waiting, func(x runstatus.Waiting) bool { return x.ID == w.ID }) {
			gone = append(gone, w.ID)
		}
	}
	return gone
}

func setStatus(c *RemoteCache, s *runstatus.Status) {
	c.Status, c.Health, c.Reasons = s, s.Health, s.Reasons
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
		if !sleepCtx(ctx, fetchDelay) {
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
	c, needStatus, started, catchUp := r.client, r.needStatus, r.started, r.catchUp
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
	caughtUp := false
	if catchUp {
		var notes []notifications.Notification
		if err := ask(ctx, c, "notifications list", nil, &notes); err != nil {
			failed = append(failed, err.Error())
		} else {
			notes = slices.DeleteFunc(notes, func(n notifications.Notification) bool { return n.Setup })
			caughtUp = k.notifications(r, func(path string, keep notifications.Keep, now time.Time) (bool, error) {
				return notifications.Sync(path, notes, started, keep, now)
			})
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
		if caughtUp {
			r.catchUp = false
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

func (k *remoteKeeper) notifications(r *keptRemote, change func(path string, keep notifications.Keep, now time.Time) (bool, error)) bool {
	changed, err := change(k.layout.RemoteNotifications(r.name), notificationKeep(k.layout), time.Now())
	if err != nil {
		logf("remote %s: notifications: %v", r.name, err)
		return false
	}
	if changed {
		k.update(r, func(c *RemoteCache) { c.NotificationsRevision++ })
	}
	return true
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

// AgentProblem is what keeps the scheduler's ssh from the SSH agent, as it found when it started.
func (a *App) AgentProblem() string {
	b, _ := os.ReadFile(a.Layout.SSHAgentProblem())
	return string(b)
}
