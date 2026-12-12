package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type NeedsApp struct{ app string }

type NeedsTurnedOff struct{ app string }

func appDependencies(needs, holds []string) []Dependency {
	var out []Dependency
	for _, n := range needs {
		out = append(out, NeedsApp{n})
	}
	for _, n := range holds {
		out = append(out, NeedsTurnedOff{n})
	}
	return out
}

func pluginAppDependencies(p pluginapi.Plugin, tools []string) []Dependency {
	var needs, holds []string
	for _, d := range p.Needs {
		if usesApp(tools, d) {
			needs = append(needs, d.App)
		}
	}
	for _, d := range p.Holds {
		if usesApp(tools, d) {
			holds = append(holds, d.App)
		}
	}
	return appDependencies(needs, holds)
}

func usesApp(tools []string, d pluginapi.AppDependency) bool {
	return len(d.Tools) == 0 || slices.ContainsFunc(tools, func(t string) bool { return slices.Contains(d.Tools, t) })
}

func (n NeedsApp) Name() string     { return n.app }
func (NeedsApp) NeedsConsent() bool { return false }

func (n NeedsApp) Unmet(a *App) *problem.Problem {
	d, state, why := a.appState(n.app)
	if state == appReady || state == appUntrusted && a.Processes.Running(d.Process) || state == appMissing && shippedApp(n.app) != nil {
		return nil
	}
	return appProblem("needs the app "+n.app, n.app, state, why)
}

func (n NeedsApp) Resolve(ctx context.Context, a *App, c claim) (func(), *os.File, error) {
	if err := a.installShipped(ctx, n.app); err != nil {
		return nil, nil, err
	}
	if !c.turn {
		return func() {}, nil, a.keepOpen(ctx, n.app)
	}
	release, f, err := use(ctx, a, n.app)
	if err != nil {
		return nil, nil, err
	}
	if err := a.openApp(ctx, n.app); err != nil {
		release()
		return nil, nil, err
	}
	return release, f, nil
}

func (n NeedsTurnedOff) Name() string     { return n.app + " turned off" }
func (NeedsTurnedOff) NeedsConsent() bool { return true }

func (n NeedsTurnedOff) Unmet(a *App) *problem.Problem {
	if _, state, why := a.appState(n.app); state != appReady {
		return appProblem("holds the app "+n.app+" closed", n.app, state, why)
	}
	return nil
}

func (n NeedsTurnedOff) Resolve(ctx context.Context, a *App, c claim) (func(), *os.File, error) {
	return a.hold(ctx, n.app, c)
}

func appsIn(deps []Dependency) (needed, held []string) {
	for _, d := range deps {
		inner, _ := unwrap(d)
		switch n := inner.(type) {
		case NeedsApp:
			needed = append(needed, n.app)
		case NeedsTurnedOff:
			held = append(held, n.app)
		}
	}
	slices.Sort(needed)
	slices.Sort(held)
	return slices.Compact(needed), slices.Compact(held)
}

func (a *App) installShipped(ctx context.Context, name string) error {
	t := shippedApp(name)
	if t == nil || externalAppStore.Exists(a.Layout, name) {
		return nil
	}
	if _, _, err := a.InstallTemplate(ctx, TemplatePlan{Name: name, Template: *t}, nil, io.Discard); err != nil {
		return err
	}
	if err := a.trustNow(name); err != nil {
		return err
	}
	logf("apps: installed %s from %s", name, t.ID)
	return nil
}

func (a *App) keepOpen(ctx context.Context, name string) error {
	if a.ExternalAppRunning(name) {
		return nil
	}
	h := apps.HoldsOf(a.Layout.Locks(), name)
	unguard, err := guardOrWait(h)
	if err == nil {
		err = a.openUnlessHeld(ctx, h, name, unguard)
	}
	if errors.As(err, new(waitError)) || errors.Is(err, errHeldClosed) {
		return nil
	}
	return err
}
