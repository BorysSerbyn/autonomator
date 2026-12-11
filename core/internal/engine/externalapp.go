package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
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
	app  string
	by   Source
	hold bool
}

func dependenciesOf(p programs.Program, by Source) []appDependency {
	var out []appDependency
	for _, n := range p.Needs {
		out = append(out, appDependency{app: n, by: by})
	}
	for _, n := range p.Holds {
		out = append(out, appDependency{app: n, by: by, hold: true})
	}
	return out
}

func appNames(deps []appDependency, held bool) []string {
	var out []string
	for _, d := range deps {
		if d.hold == held && !slices.Contains(out, d.app) {
			out = append(out, d.app)
		}
	}
	return out
}

func neededAndHeld(who string, needed, held []string) error {
	for _, name := range held {
		if slices.Contains(needed, name) {
			return fmt.Errorf("%s both needs and holds %s: an app it holds closed can't be running for it", who, name)
		}
	}
	return nil
}

const scriptTimeout = 30 * time.Second

func (a *App) OpenExternalApp(ctx context.Context, name string) error {
	d, err := a.FindExternalApp(name)
	if err != nil {
		return err
	}
	if by := a.heldBy(name); len(by) > 0 {
		return fmt.Errorf("%s is held closed by %s: it opens again when they're done", name, strings.Join(by, ", "))
	}
	if a.Processes.Running(d.Process) {
		return nil
	}
	if err := a.appScriptTrusted(d, "isn't running, and its start script"); err != nil {
		return err
	}
	if err := runAppScript(ctx, d, d.Start); err != nil {
		return fmt.Errorf("%s's start script failed: %w", name, err)
	}
	if !a.awaitApp(ctx, d, true) {
		return fmt.Errorf("%s isn't running: it didn't start within %s of its start script", name, a.Processes.Wait)
	}
	return nil
}

func (a *App) appScriptTrusted(d apps.ExternalApp, what string) error {
	why, _, err := a.TrustProblem(ExternalAppInstallation(d))
	switch {
	case err != nil:
		return err
	case why != "":
		return fmt.Errorf("%s %s isn't trusted (%s): review it with `%s apps trust %s`", d.Name, what, why, product.Command, d.Name)
	}
	return nil
}

func runAppScript(ctx context.Context, d apps.ExternalApp, script string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	sctx, cancel := context.WithTimeout(ctx, scriptTimeout)
	defer cancel()
	_, err = programs.Exec(sctx, programs.Invocation{Executable: script, Dir: d.Dir, Env: programs.Environment(home, nil)})
	return err
}

func (a *App) awaitApp(ctx context.Context, d apps.ExternalApp, running bool) bool {
	deadline := time.Now().Add(a.Processes.Wait)
	for a.Processes.Running(d.Process) != running {
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(250 * time.Millisecond):
		}
	}
	return true
}

func (a *App) heldBy(name string) []string { return apps.HoldsOf(a.Layout.Locks(), name).Holders() }

func heldText(name string, by []string) string {
	return name + " held closed by " + strings.Join(by, ", ")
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
		if state == appReady || state == appUntrusted && a.Processes.Running(d.Process) {
			continue
		}
		out = append(out, appProblem(who+" needs the app "+name, name, state, why))
	}
	return out
}

func (a *App) heldAppProblems(names []string) []problem.Problem {
	var out []problem.Problem
	for _, name := range names {
		if _, state, why := a.appState(name); state != appReady {
			out = append(out, appProblem("it holds the app "+name+" closed", name, state, why))
		}
	}
	return out
}

func appProblem(what, name string, state appState, why string) problem.Problem {
	p := problem.Problem{Text: what + ", which " + strings.TrimPrefix(appStateText(state, why), "it ")}
	switch state {
	case appMissing:
		p.Fix = appInstallFix(name)
	case appUntrusted:
		p.Fix = product.Command + " apps trust " + name
	}
	return p
}

func appStateText(state appState, why string) string {
	switch state {
	case appMissing:
		return "it isn't installed"
	case appBroken:
		return "it doesn't load: " + why
	case appUntrusted:
		return "it isn't trusted (" + why + ")"
	}
	return "it's ready"
}

func (a *App) ExternalAppRunning(name string) bool {
	d, err := a.FindExternalApp(name)
	return err == nil && a.Processes.Running(d.Process)
}

func appInstallFix(name string) string {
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
