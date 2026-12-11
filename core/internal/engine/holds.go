package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
)

var turnPoll = 500 * time.Millisecond

type turnStep func() (release func(), inherit *os.File, err error)

type waitError struct{ reason string }

func (e waitError) Error() string { return e.reason }

func appClaims(ctx context.Context, a *App, x *Hook, dryRun bool) ([]turnStep, error) {
	needed, held, err := x.appsOf(a)
	if err != nil {
		return nil, err
	}
	if dryRun {
		held = nil
	}
	var steps []turnStep
	for _, name := range slices.Sorted(slices.Values(append(slices.Clone(needed), held...))) {
		if slices.Contains(held, name) {
			steps = append(steps, holdStep(a, name, x.Name()))
		} else {
			steps = append(steps, useStep(ctx, a, name))
		}
	}
	return steps, nil
}

func guardOrWait(h apps.Holds) (func(), error) {
	unguard, err := h.Guard(false)
	if errors.Is(err, filelock.ErrHeld) {
		return nil, waitError{}
	}
	return unguard, err
}

func guardWhenFree(ctx context.Context, h apps.Holds) (func(), error) {
	for {
		unguard, err := h.Guard(false)
		if !errors.Is(err, filelock.ErrHeld) {
			return unguard, err
		}
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-time.After(turnPoll):
		}
	}
}

func useStep(ctx context.Context, a *App, name string) turnStep {
	return func() (func(), *os.File, error) {
		h := apps.HoldsOf(a.Layout.Locks(), name)
		unguard, err := guardOrWait(h)
		if err != nil {
			return nil, nil, err
		}
		defer unguard()
		if by := a.reopenUnheld(ctx, name); len(by) > 0 {
			verb := "holds"
			if len(by) > 1 {
				verb = "hold"
			}
			return nil, nil, waitError{fmt.Sprintf("waiting for %s: %s %s it closed", name, strings.Join(by, ", "), verb)}
		}
		f, release, err := h.Use()
		return release, f, err
	}
}

func holdStep(a *App, name, by string) turnStep {
	return func() (func(), *os.File, error) {
		h := apps.HoldsOf(a.Layout.Locks(), name)
		unguard, err := guardOrWait(h)
		if err != nil {
			return nil, nil, err
		}
		defer unguard()
		f, free, err := h.Hold(by)
		switch {
		case errors.Is(err, apps.ErrInUse):
			return nil, nil, waitError{"waiting for " + name + ": " + err.Error()}
		case errors.Is(err, filelock.ErrHeld):
			return nil, nil, waitError{}
		case err != nil:
			return nil, nil, err
		}
		return func() {
			unguard, err := h.Guard(true)
			free()
			if err != nil {
				logf("apps: %s: %v", name, err)
				return
			}
			defer unguard()
			a.reopenUnheld(context.Background(), name)
		}, f, nil
	}
}

func (a *App) reopenUnheld(ctx context.Context, name string) []string {
	h := apps.HoldsOf(a.Layout.Locks(), name)
	if by := h.Holders(); len(by) > 0 {
		return by
	}
	wasRunning, closed := h.Record()
	if !closed {
		return nil
	}
	if err := h.ClearRecord(); err != nil {
		logf("apps: %s: %v", name, err)
	}
	if !wasRunning {
		return nil
	}
	if _, state, why := a.appState(name); state != appReady {
		logf("apps: not reopening %s, held closed until now: %s", name, appStateText(state, why))
		return nil
	}
	if err := a.openApp(ctx, name); err != nil {
		logf("apps: reopening %s, held closed until now: %v", name, err)
	}
	return nil
}

func recoverHolds(ctx context.Context, a *App) {
	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		h := apps.HoldsOf(a.Layout.Locks(), name)
		unguard, err := h.Guard(false)
		if errors.Is(err, filelock.ErrHeld) {
			continue
		}
		if err != nil {
			logf("apps: %s: %v", name, err)
			continue
		}
		a.reopenUnheld(ctx, name)
		unguard()
	}
}

func (a *App) closeExternalApp(ctx context.Context, name string) error {
	h := apps.HoldsOf(a.Layout.Locks(), name)
	unguard, err := guardWhenFree(ctx, h)
	if err != nil {
		return err
	}
	defer unguard()
	d, err := a.installedApp(name, "it holds the app "+name+" closed")
	if err != nil {
		return err
	}
	running := a.Processes.Running(d.Process)
	if running {
		if err := a.appScriptTrusted(d, "is running, and its stop script"); err != nil {
			return err
		}
	}
	if _, closed := h.Record(); !closed {
		if err := h.WriteRecord(running); err != nil {
			return err
		}
	}
	if !running {
		return nil
	}
	if err := runAppScript(ctx, d, d.Stop); err != nil {
		return fmt.Errorf("%s's stop script failed: %w", name, err)
	}
	if !a.awaitApp(ctx, d, false) {
		return fmt.Errorf("%s is still running: it didn't quit within %s of its stop script", name, a.Processes.Wait)
	}
	return nil
}

var errHeldClosed = errors.New("held closed")

func (a *App) OpenExternalApp(ctx context.Context, name string) error {
	h := apps.HoldsOf(a.Layout.Locks(), name)
	unguard, err := guardWhenFree(ctx, h)
	if err != nil {
		return err
	}
	return a.openUnlessHeld(ctx, h, name, unguard)
}

func (a *App) openUnlessHeld(ctx context.Context, h apps.Holds, name string, unguard func()) error {
	if by := h.Holders(); len(by) > 0 {
		unguard()
		return fmt.Errorf("%s is %w by %s: it opens again when they're done", name, errHeldClosed, strings.Join(by, ", "))
	}
	_, release, err := h.Use()
	unguard()
	if err != nil {
		return err
	}
	defer release()
	return a.openApp(ctx, name)
}
