package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const requestSettle = 3 * time.Second

var (
	followPoll = 2 * time.Second
	followFor  = 3 * time.Minute
)

type permissionRequests struct {
	ctx   context.Context
	g     *graph
	check func()

	mu        sync.Mutex
	asking    map[string]chan struct{}
	following map[string]bool
}

func newPermissionRequests(ctx context.Context, g *graph, check func()) *permissionRequests {
	return &permissionRequests{ctx: ctx, g: g, check: check, asking: map[string]chan struct{}{}, following: map[string]bool{}}
}

func (r *permissionRequests) request(ctx context.Context, name string) (PermissionRequestFacts, error) {
	if !permissions.Known(name) {
		return PermissionRequestFacts{}, fmt.Errorf("unknown permission %q (one of: %s)", name, strings.Join(permissions.Names(), ", "))
	}
	ok, why := canRequestPermission(name)
	select {
	case <-r.ask(name, ok):
	case <-time.After(requestSettle):
	case <-ctx.Done():
		return PermissionRequestFacts{}, ctx.Err()
	}
	a := r.g.current()
	users := a.dependents()
	out := PermissionRequestFacts{PermissionFacts: Permission{name}.view(a, users), Asked: ok}
	if !ok {
		out.Why = said.T(why)
	}
	out.instruct()
	return out, users.err
}

func (r *permissionRequests) ask(name string, ok bool) <-chan struct{} {
	go r.follow(name)
	r.mu.Lock()
	defer r.mu.Unlock()
	if answered, asking := r.asking[name]; asking {
		return answered
	}
	answered := make(chan struct{})
	r.asking[name] = answered
	go func() {
		if ok {
			logf("permissions: asking the OS for %s", name)
			requestPermission(name)
		} else {
			logf("permissions: can't ask the OS for %s", name)
		}
		r.check()
		logf("permissions: %s is %s", name, r.g.permission(name).status())
		r.mu.Lock()
		delete(r.asking, name)
		r.mu.Unlock()
		close(answered)
	}()
	return answered
}

func (r *permissionRequests) follow(name string) {
	r.mu.Lock()
	if r.following[name] {
		r.mu.Unlock()
		return
	}
	r.following[name] = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.following, name)
		r.mu.Unlock()
	}()
	for deadline := time.Now().Add(followFor); time.Now().Before(deadline) && sysenv.Wait(r.ctx, followPoll); {
		was := r.g.permission(name).status()
		r.check()
		if now := r.g.permission(name).status(); now != was && now != permissions.NotChecked {
			logf("permissions: %s is %s now", name, now)
			return
		}
	}
}
