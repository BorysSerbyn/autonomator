package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
)

type turnStep func() (release func(), err error)

type waitError struct{ reason string }

func (e waitError) Error() string { return e.reason }

func appClaims(ctx context.Context, a *App, x *Hook) ([]turnStep, error) {
	deps := x.action.apps(a)
	needed, held := appNames(deps, false), appNames(deps, true)
	if err := neededAndHeld(x.Name(), needed, held); err != nil {
		return nil, err
	}
	var steps []turnStep
	for _, name := range slices.Sorted(slices.Values(append(slices.Clone(needed), held...))) {
		if slices.Contains(held, name) {
			steps = append(steps, holdStep(ctx, a, name, x.Name()))
		} else {
			steps = append(steps, useStep(ctx, a, name))
		}
	}
	return steps, nil
}

func useStep(ctx context.Context, a *App, name string) turnStep {
	return func() (func(), error) {
		h := apps.HoldsOf(a.Layout.Locks(), name)
		unguard, err := h.Guard()
		if err != nil {
			return nil, err
		}
		defer unguard()
		if by := a.reopenUnheld(ctx, name); len(by) > 0 {
			verb := "holds"
			if len(by) > 1 {
				verb = "hold"
			}
			return nil, waitError{fmt.Sprintf("waiting for %s: %s %s it closed", name, strings.Join(by, ", "), verb)}
		}
		return h.Use()
	}
}

func holdStep(ctx context.Context, a *App, name, by string) turnStep {
	return func() (func(), error) {
		h := apps.HoldsOf(a.Layout.Locks(), name)
		unguard, err := h.Guard()
		if err != nil {
			return nil, err
		}
		defer unguard()
		a.reopenUnheld(ctx, name)
		free, err := h.Hold(by)
		if errors.Is(err, apps.ErrInUse) {
			return nil, waitError{"waiting for " + name + ": " + err.Error()}
		}
		if err != nil {
			return nil, err
		}
		return func() {
			unguard, err := h.Guard()
			free()
			if err != nil {
				logf("apps: %s: %v", name, err)
				return
			}
			defer unguard()
			a.reopenUnheld(context.WithoutCancel(ctx), name)
		}, nil
	}
}

func (a *App) reopenUnheld(ctx context.Context, name string) []string {
	h := apps.HoldsOf(a.Layout.Locks(), name)
	if by := h.Holders(); len(by) > 0 {
		return by
	}
	wasRunning, closed := h.Closed()
	if !closed {
		return nil
	}
	if err := h.Reopened(); err != nil {
		logf("apps: %s: %v", name, err)
	}
	if !wasRunning {
		return nil
	}
	if _, state, why := a.appState(name); state != appReady {
		logf("apps: not reopening %s, held closed until now: %s", name, appStateText(state, why))
		return nil
	}
	if err := a.OpenExternalApp(ctx, name); err != nil {
		logf("apps: reopening %s, held closed until now: %v", name, err)
	}
	return nil
}

func recoverHolds(ctx context.Context, a *App) {
	for _, name := range apps.Closed(a.Layout.Locks()) {
		h := apps.HoldsOf(a.Layout.Locks(), name)
		unguard, err := h.Guard()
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
	unguard, err := h.Guard()
	if err != nil {
		return err
	}
	defer unguard()
	if _, closed := h.Closed(); closed {
		return nil
	}
	d, err := a.FindExternalApp(name)
	if err != nil {
		return err
	}
	running := a.Processes.Running(d.Process)
	if running {
		if err := a.appScriptTrusted(d, "is running, and its stop script"); err != nil {
			return err
		}
	}
	if err := h.Close(running); err != nil || !running {
		return err
	}
	if err := runAppScript(ctx, d, d.Stop); err != nil {
		return fmt.Errorf("%s's stop script failed: %w", name, err)
	}
	if !a.awaitApp(ctx, d, false) {
		return fmt.Errorf("%s is still running: it didn't quit within %s of its stop script", name, a.Processes.Wait)
	}
	return nil
}
