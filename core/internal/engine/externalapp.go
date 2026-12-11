package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type externalApp struct{ d apps.ExternalApp }

func (x *externalApp) Name() string                 { return x.d.Name }
func (x *externalApp) Path() string                 { return x.d.Path }
func (x *externalApp) Description() string          { return x.d.Description }
func (x *externalApp) Source() string               { return x.d.Source }
func (x *externalApp) Settings() []settings.Setting { return nil }
func (x *externalApp) Store() *Store                { return externalAppStore }
func (x *externalApp) secrets() []programs.Secret   { return nil }
func (x *externalApp) needs(*App) []need            { return nil }

func (x *externalApp) approval(*App) (trust.Approval, error) {
	start, err := programs.Checksum(x.d.Start)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its start script can't be read: %w", err)
	}
	stop, err := programs.Checksum(x.d.Stop)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its stop script can't be read: %w", err)
	}
	return trust.Approval{ExternalApp: &trust.ExternalApp{Process: x.d.Process, Start: start, Stop: stop,
		Description: programs.ChecksumText(x.d.Source)}}, nil
}

func init() {
	externalAppStore.load = folderLoad(externalAppStore, apps.In, func(Layout) func(apps.ExternalApp) Installation {
		return func(d apps.ExternalApp) Installation { return &externalApp{d: d} }
	})
	externalAppStore.add = func(a *App, name, from string, replace bool) (string, error) {
		d, err := a.AddExternalApp(name, from, replace)
		return d.Path, err
	}
}

func ExternalAppInstallation(d apps.ExternalApp) Installation { return &externalApp{d: d} }

func (a *App) AddExternalApp(name, from string, replace bool) (apps.ExternalApp, error) {
	return add(a, externalAppStore, apps.In(a.Layout.Apps()), name, from, replace, nil)
}

func (a *App) ExternalApps() ([]apps.ExternalApp, []Broken, error) {
	installations, broken, err := a.group(GroupApps)
	var out []apps.ExternalApp
	for _, x := range as[*externalApp](installations) {
		out = append(out, x.d)
	}
	return out, broken, err
}

func (a *App) FindExternalApp(name string) (apps.ExternalApp, error) {
	x, err := findAs[*externalApp](a, GroupApps, name)
	if err != nil {
		return apps.ExternalApp{}, err
	}
	return x.d, nil
}

type appDependency struct {
	app string
	by  Source
}

func dependenciesOf(p programs.Program, by Source) []appDependency {
	out := make([]appDependency, len(p.Needs))
	for i, n := range p.Needs {
		out[i] = appDependency{app: n, by: by}
	}
	return out
}

func appNames(deps []appDependency) []string {
	var out []string
	for _, d := range deps {
		if !slices.Contains(out, d.app) {
			out = append(out, d.app)
		}
	}
	return out
}

const startScriptTimeout = 30 * time.Second

func (a *App) OpenExternalApp(ctx context.Context, name string) error {
	d, err := a.FindExternalApp(name)
	if err != nil {
		return err
	}
	if a.Processes.Running(d.Process) {
		return nil
	}
	why, _, err := a.TrustProblem(ExternalAppInstallation(d))
	switch {
	case err != nil:
		return err
	case why != "":
		return fmt.Errorf("%s isn't running, and its start script isn't trusted (%s): review it with `%s apps trust %s`", name, why, product.Command, name)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	sctx, cancel := context.WithTimeout(ctx, startScriptTimeout)
	defer cancel()
	if _, err := programs.Exec(sctx, programs.Invocation{Executable: d.Start, Dir: d.Dir, Env: programs.Environment(home, nil)}); err != nil {
		return fmt.Errorf("%s's start script failed: %w", name, err)
	}
	deadline := time.Now().Add(a.Processes.StartWait)
	for !a.Processes.Running(d.Process) {
		if time.Now().After(deadline) {
			return fmt.Errorf("%s isn't running: it didn't start within %s of its start script", name, a.Processes.StartWait)
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(250 * time.Millisecond):
		}
	}
	return nil
}

type appState int

const (
	appReady appState = iota
	appMissing
	appBroken
	appUntrusted
)

func (a *App) appState(name string) (apps.ExternalApp, appState, string) {
	d, err := a.FindExternalApp(name)
	var broken Broken
	switch {
	case err == nil:
	case !externalAppStore.Exists(a.Layout, name):
		return d, appMissing, ""
	case errors.As(err, &broken):
		return d, appBroken, broken.Err.Error()
	default:
		return d, appBroken, err.Error()
	}
	why, _, err := a.TrustProblem(ExternalAppInstallation(d))
	switch {
	case err != nil:
		return d, appBroken, err.Error()
	case why != "":
		return d, appUntrusted, why
	}
	return d, appReady, ""
}

func (a *App) appProblems(who string, names []string) []problem.Problem {
	var out []problem.Problem
	for _, name := range names {
		d, state, why := a.appState(name)
		if state != appMissing && state != appBroken && a.Processes.Running(d.Process) {
			continue
		}
		switch state {
		case appMissing:
			out = append(out, problem.Problem{Text: who + " needs the app " + name + ", which isn't installed", Fix: a.appInstallFix(name)})
		case appBroken:
			out = append(out, problem.Problem{Text: fmt.Sprintf("%s needs the app %s, which doesn't load: %s", who, name, why)})
		case appUntrusted:
			out = append(out, problem.Problem{Text: who + " needs the app " + name + ", which isn't trusted (" + why + ")",
				Fix: product.Command + " apps trust " + name})
		}
	}
	return out
}

func (a *App) ExternalAppRunning(name string) bool {
	d, err := a.FindExternalApp(name)
	return err == nil && a.Processes.Running(d.Process)
}

func (a *App) appInstallFix(name string) string {
	if dir, err := product.Templates(); err == nil {
		if list, err := templates.List(dir); err == nil {
			for _, t := range list {
				if t.Kind == templates.KindApp && t.Name == name && t.RunsHere() {
					return product.Command + " templates install " + t.ID
				}
			}
		}
	}
	return product.Command + " apps add " + name + " --from <folder>/" + apps.DescriptionFile
}
