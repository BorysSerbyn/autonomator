package engine

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const WakePoll = 250 * time.Millisecond

var (
	followPoll = 2 * time.Second
	followFor  = 3 * time.Minute
)

func (a *App) Wake() error {
	return os.WriteFile(a.Layout.WakeRequest(), nil, 0o600)
}

func (a *App) Changed(now time.Time) error {
	return errors.Join(a.WriteStatus(now), a.Wake())
}

type waker struct{ c chan struct{} }

func newWaker() *waker { return &waker{c: make(chan struct{}, 1)} }

func (w *waker) poke() {
	select {
	case w.c <- struct{}{}:
	default:
	}
}

func watchWake(ctx context.Context, path string, w *waker) {
	t := time.NewTicker(WakePoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if os.Remove(path) == nil {
			w.poke()
		}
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
