package engine

import (
	"context"
	"io"
	"os"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type ExternalApp struct{ name string }

func (e ExternalApp) Name() string { return e.name }

func (e ExternalApp) Unmet(a *App, off bool) *problem.Problem {
	_, state, why := a.appState(e.name)
	switch {
	case state == appReady:
		return nil
	case off:
		return appProblem("holds the app "+e.name+" closed", e.name, state, why)
	case state == appMissing && shippedApp(e.name) != nil:
		return nil
	}
	return appProblem("needs the app "+e.name, e.name, state, why)
}

func (e ExternalApp) Resolve(ctx context.Context, a *App, off bool, c claim) (func(), *os.File, error) {
	if off {
		return a.hold(ctx, e.name, c)
	}
	if err := a.installShipped(ctx, e.name); err != nil {
		return nil, nil, err
	}
	release, f, err := use(ctx, a, e.name)
	if err != nil {
		return nil, nil, err
	}
	if err := a.openApp(ctx, e.name); err != nil {
		release()
		return nil, nil, err
	}
	return release, f, nil
}

func programDependencies(p programs.Program) Dependencies {
	var ds Dependencies
	for _, id := range p.Permissions {
		ds.Add(Permission{id}, false)
	}
	for _, app := range p.Apps {
		ds.Add(ExternalApp{app.Name}, app.Off)
	}
	if len(p.Secrets) > 0 {
		ds.Add(SignIn{p.Name, p.Kind}, false)
	}
	return ds
}

func (ds Dependencies) apps(a *App, off bool) []string {
	var out []string
	for _, r := range ds.walk(a, false) {
		if app, ok := r.Dependency.(ExternalApp); ok && r.Off == off {
			out = append(out, app.name)
		}
	}
	slices.Sort(out)
	return out
}

func usesApp(tools []string, app pluginapi.App) bool {
	return len(app.Tools) == 0 || slices.ContainsFunc(tools, func(t string) bool { return slices.Contains(app.Tools, t) })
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
