package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type appInstallation struct{ d apps.ExternalApp }

func (x *appInstallation) Name() string                   { return x.d.Name }
func (x *appInstallation) Path() string                   { return x.d.Path }
func (x *appInstallation) Description() string            { return x.d.Description }
func (x *appInstallation) Source() string                 { return x.d.Source }
func (x *appInstallation) Settings() []settings.Setting   { return nil }
func (x *appInstallation) Store() *Store                  { return externalAppStore }
func (x *appInstallation) secrets() []programs.Secret     { return nil }
func (x *appInstallation) Dependencies(*App) Dependencies { return nil }
func (x *appInstallation) View() DependentView            { return viewOf(x) }

func (x *appInstallation) approval(*App) (trust.Approval, error) {
	sums := map[string]string{}
	for what, path := range map[string]string{"running": x.d.Running, "start": x.d.Start, "stop": x.d.Stop} {
		sum, err := programs.Checksum(path)
		if err != nil {
			return trust.Approval{}, fmt.Errorf("its %s script can't be read: %w", what, err)
		}
		sums[what] = sum
	}
	return trust.Approval{ExternalApp: &trust.ExternalApp{Running: sums["running"], Start: sums["start"], Stop: sums["stop"],
		Description: programs.ChecksumText(x.d.Source)}}, nil
}

func init() {
	externalAppStore.load = folderLoad(externalAppStore, apps.In, func(Layout) func(apps.ExternalApp) Installation {
		return func(d apps.ExternalApp) Installation { return &appInstallation{d: d} }
	})
	externalAppStore.add = func(a *App, name, from string, replace bool) (string, error) {
		d, err := a.AddExternalApp(name, from, replace)
		return d.Path, err
	}
}

func ExternalAppInstallation(d apps.ExternalApp) Installation { return &appInstallation{d: d} }

func (a *App) AddExternalApp(name, from string, replace bool) (apps.ExternalApp, error) {
	return add(a, externalAppStore, apps.In(a.Layout.Apps()), name, from, replace, nil)
}

func (a *App) ExternalApps() ([]apps.ExternalApp, []Broken, error) {
	installations, broken, err := a.group(GroupApps)
	var out []apps.ExternalApp
	for _, x := range as[*appInstallation](installations) {
		out = append(out, x.d)
	}
	return out, broken, err
}

func (a *App) FindExternalApp(name string) (apps.ExternalApp, error) {
	x, err := findAs[*appInstallation](a, GroupApps, name)
	if err != nil {
		return apps.ExternalApp{}, err
	}
	return x.d, nil
}

const scriptTimeout = 30 * time.Second

var appWait, appPoll = 20 * time.Second, 250 * time.Millisecond

func (a *App) installedApp(name, what string) (apps.ExternalApp, error) {
	d, err := a.FindExternalApp(name)
	if err != nil && !externalAppStore.Exists(a.Layout, name) {
		return d, appProblem(what, name, appMissing, "").Err()
	}
	return d, err
}

func (a *App) openApp(ctx context.Context, name string) error {
	d, err := a.installedApp(name, "it needs the app "+name)
	if err != nil {
		return err
	}
	if err := a.appScriptsTrusted(d); err != nil {
		return err
	}
	if running, err := a.running.Check(ctx, d); err != nil || running {
		return wrapApp(name, err)
	}
	if err := d.RunScript(ctx, d.Start, scriptTimeout); err != nil {
		return fmt.Errorf("%s's start script failed: %w", name, err)
	}
	if !a.awaitApp(ctx, d, true) {
		return fmt.Errorf("%s isn't running: its running script didn't say so within %s of its start script", name, appWait)
	}
	return nil
}

func (a *App) appScriptsTrusted(d apps.ExternalApp) error {
	why, _, err := a.TrustProblem(ExternalAppInstallation(d))
	switch {
	case err != nil:
		return err
	case why != "":
		return fmt.Errorf("%s's scripts aren't trusted (%s): review them with `%s apps trust %s`", d.Name, why, product.Command, d.Name)
	}
	return nil
}

func (a *App) appRunning(d apps.ExternalApp) bool {
	if a.appScriptsTrusted(d) != nil {
		return false
	}
	running, err := a.running.Recent(d)
	return err == nil && running
}

func (a *App) awaitApp(ctx context.Context, d apps.ExternalApp, running bool) bool {
	deadline := time.Now().Add(appWait)
	for {
		if now, err := a.running.Check(ctx, d); err == nil && now == running {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(appPoll):
		}
	}
}

func wrapApp(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", name, err)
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
	return err == nil && a.appRunning(d)
}

func appInstallFix(name string) string {
	if t := shippedApp(name); t != nil {
		return product.Command + " templates install " + t.ID
	}
	return product.Command + " apps add " + name + " --from <folder>/" + apps.DescriptionFile
}

func shippedApp(name string) *templates.Template {
	list, err := shipped()
	if err != nil {
		return nil
	}
	if i := slices.IndexFunc(list, func(t templates.Template) bool { return t.Kind == templates.KindApp && t.Name == name }); i >= 0 {
		return &list[i]
	}
	return nil
}

type ExternalAppScript struct {
	Path     string `json:"path"`
	Checksum string `json:"checksum" desc:"Checksum is its SHA-256 (trust is keyed to it)."`
}

type ExternalAppTrustOutput struct {
	App     string            `json:"app"`
	Running ExternalAppScript `json:"running" desc:"Running is the script that says whether it's running; like Start and Stop, it runs only once trusted."`
	Start   ExternalAppScript `json:"start"`
	Stop    ExternalAppScript `json:"stop"`
	Changes []string          `json:"changes" desc:"Changes since it was last trusted (empty for a first trust)."`
	Trusted bool              `json:"trusted"`
}

func (a *App) ExternalAppTrust(name string) (ExternalAppTrustOutput, Review, error) {
	d, err := a.FindExternalApp(name)
	if err != nil {
		return ExternalAppTrustOutput{}, Review{}, err
	}
	review, err := a.Review(ExternalAppInstallation(d))
	if err != nil {
		return ExternalAppTrustOutput{}, review, err
	}
	sums := review.Approval.ExternalApp
	return ExternalAppTrustOutput{App: d.Name, Running: ExternalAppScript{d.Running, sums.Running}, Start: ExternalAppScript{d.Start, sums.Start},
		Stop: ExternalAppScript{d.Stop, sums.Stop}, Changes: append([]string{}, review.Changes...), Trusted: review.Trusted}, review, nil
}

func appProblem(what, name string, state appState, why string) *problem.Problem {
	p := &problem.Problem{Text: what + ", which " + strings.TrimPrefix(appStateText(state, why), "it "), Outcome: runstatus.OutcomeFailed}
	switch state {
	case appMissing:
		p.Fix = appInstallFix(name)
	case appUntrusted:
		p.Fix, p.Untrusted = product.Command+" apps trust "+name, name
	}
	return p
}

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

func appsIn(ns []node) (on, off []string) {
	for app, n := range reachedOf[ExternalApp](ns) {
		if n.Off {
			off = append(off, app.name)
		} else {
			on = append(on, app.name)
		}
	}
	return on, off
}
