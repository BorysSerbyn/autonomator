package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
)

var turnPoll = 500 * time.Millisecond

func lockStep(path string) turnStep {
	return func() (func(), error) {
		unlock, err := filelock.Lock(path, false)
		if errors.Is(err, filelock.ErrHeld) {
			return nil, waitError{}
		}
		return unlock, err
	}
}

func takeTurn(ctx context.Context, a *App, x *Hook, parallel bool, waiting func(reason string)) (release func(), err error) {
	claims, err := appClaims(ctx, a, x)
	if err != nil {
		return nil, err
	}
	steps := append([]turnStep{lockStep(a.Layout.RoutineLock(x.Name()))}, claims...)
	if !parallel {
		steps = append(steps, lockStep(a.Layout.RunQueueLock()))
	}
	var unlocks []func()
	release = func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
	said := "-"
	for _, step := range steps {
		for {
			unlock, err := step()
			if err == nil {
				unlocks = append(unlocks, unlock)
				break
			}
			var wait waitError
			if !errors.As(err, &wait) {
				release()
				return nil, err
			}
			if wait.reason != said {
				said = wait.reason
				waiting(wait.reason)
			}
			select {
			case <-ctx.Done():
				release()
				return nil, context.Cause(ctx)
			case <-time.After(turnPoll):
			}
		}
	}
	return release, nil
}

var ErrStopped = errors.New("stopped on request")

func (a *App) RequestStop(routine string, catchUp bool) error {
	req := a.stopRequest(routine, catchUp)
	if err := os.MkdirAll(filepath.Dir(req), 0o700); err != nil {
		return err
	}
	return os.WriteFile(req, []byte(time.Now().Format(time.RFC3339)), 0o600)
}

func (a *App) CancelStop(routine string, catchUp bool) {
	_ = os.Remove(a.stopRequest(routine, catchUp))
}

func (a *App) stopRequest(routine string, catchUp bool) string {
	if catchUp {
		return a.Layout.CatchUpStop(routine)
	}
	return a.Layout.StopRequest(routine)
}

var stopPoll = time.Second

func watchStop(ctx context.Context, path string, since time.Time) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	quit, poll := make(chan struct{}), stopPoll
	go func() {
		t := time.NewTicker(poll)
		defer t.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				if fi, err := os.Stat(path); err == nil && !fi.ModTime().Before(since) {
					_ = os.Remove(path)
					cancel(ErrStopped)
					return
				}
			}
		}
	}()
	return ctx, func() {
		close(quit)
		cancel(nil)
		if fi, err := os.Stat(path); err == nil && !fi.ModTime().Before(since) {
			_ = os.Remove(path)
		}
	}
}
