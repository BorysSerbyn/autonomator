package engine

import (
	"context"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

var (
	followPoll = 2 * time.Second
	followFor  = 3 * time.Minute
)

type waker struct{ c chan struct{} }

func newWaker() *waker { return &waker{c: make(chan struct{}, 1)} }

func (w *waker) poke() {
	select {
	case w.c <- struct{}{}:
	default:
	}
}

type follower struct {
	wake       *waker
	poll, span time.Duration

	mu        sync.Mutex
	following map[string]bool
}

func newFollower(w *waker) *follower {
	return &follower{wake: w, poll: followPoll, span: followFor, following: map[string]bool{}}
}

func (f *follower) follow(ctx context.Context, a *App, name string) {
	f.mu.Lock()
	if f.following[name] {
		f.mu.Unlock()
		return
	}
	f.following[name] = true
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		delete(f.following, name)
		f.mu.Unlock()
	}()
	for deadline := time.Now().Add(f.span); time.Now().Before(deadline); {
		if !sysenv.Wait(ctx, f.poll) {
			return
		}
		was := a.PermissionState().Of(name)
		if now := checkAll()[name]; now != was && now != permissions.NotChecked {
			logf("permissions: %s is %s now; acting on it", name, now)
			f.wake.poke()
			return
		}
	}
}
