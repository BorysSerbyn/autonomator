package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
)

const requestPoll = 500 * time.Millisecond

func recordDependencies(a *App, pl *pipeline, now time.Time) {
	changed, err := recordUnmet(a)
	if err != nil {
		logf("dependencies: %v", err)
	}
	if len(changed) == 0 {
		return
	}
	logf("dependencies: changed for %s; their health starts afresh", strings.Join(changed, ", "))
	pl.runner.ClearErrors(changed)
	if err := a.change(&healthReset{Names: changed, At: now}); err != nil {
		logf("run status: %v", err)
	}
}

func recordUnmet(a *App) ([]string, error) {
	unmet := map[string][]string{}
	all, _ := a.installations()
	for _, x := range all {
		unmet[x.Name()] = []string{}
		blocked := map[problem.Thing]bool{}
		for _, p := range a.held().unmet(x.Dependencies(a)) {
			blocked[p.On] = true
		}
		for _, n := range x.Dependencies(a).walk(a) {
			if blocked[n.Dependency] {
				unmet[x.Name()] = append(unmet[x.Name()], unmetKey(n.Name(), n.Off))
			}
		}
	}
	var before map[string][]string
	if b, err := os.ReadFile(a.Layout.Unmet()); err == nil {
		_ = json.Unmarshal(b, &before)
	}
	var changed []string
	for name, now := range unmet {
		if was, ok := before[name]; ok && !slices.Equal(was, now) {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	return changed, atomicfile.WriteJSON(a.Layout.Unmet(), unmet)
}

func unmetKey(name string, off bool) string {
	if off {
		return name + " off"
	}
	return name
}

func servePermissionRequests(ctx context.Context, a *App, f *follower) {
	t := time.NewTicker(requestPoll)
	defer t.Stop()
	dir := a.Layout.PermissionRequests()
	var mu sync.Mutex
	asking := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if err := os.Remove(filepath.Join(dir, name)); err != nil || !permissions.Known(name) {
				continue
			}
			ok, why := canRequestPermission(name)
			mu.Lock()
			already := asking[name]
			asking[name] = asking[name] || ok
			mu.Unlock()
			if err := permissions.Update(a.Layout.Permissions(), func(s *permissions.State) {
				if s.Requests == nil {
					s.Requests = map[string]permissions.Request{}
				}
				s.Requests[name] = permissions.Request{At: time.Now(), Asked: ok, Why: why}
			}); err != nil {
				logf("permissions: %v", err)
			}
			go f.follow(ctx, a, name)
			if !ok {
				logf("permissions: can't ask the OS for %s: %s", name, why)
				continue
			}
			if already {
				continue
			}
			logf("permissions: asking the OS for %s", name)
			go func() {
				requestPermission(name)
				mu.Lock()
				delete(asking, name)
				mu.Unlock()
				if err := a.RecordPermissions(time.Now()); err != nil {
					logf("permissions: %v", err)
				}
				logf("permissions: %s is %s", name, a.PermissionState().Of(name))
				f.wake.poke()
			}()
		}
	}
}

type healthReset struct {
	Names []string
	At    time.Time
}

func (c *healthReset) Apply(g *graph) error {
	for _, name := range c.Names {
		if x, err := g.automationNamed(name); err == nil {
			x.changeRuns(func(r *runstatus.Ran) { r.HealthResetAt = &c.At })
		}
	}
	return nil
}
