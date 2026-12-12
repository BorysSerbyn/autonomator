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
func (x *appInstallation) Store() Store                   { return Apps }
func (x *appInstallation) secrets() []programs.Secret     { return nil }
func (x *appInstallation) Dependencies(*App) Dependencies { return nil }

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

var appFiles = []string{apps.DescriptionFile}

type appStore struct{ place }

func (s *appStore) load(l Layout) ([]Installation, []Broken, error) {
	set, err := apps.In(l.Apps()).Load()
	return folderLoad(set, err, func(d apps.ExternalApp) Installation { return &appInstallation{d: d} })
}

func (s *appStore) add(a *App, name, from string, replace bool) (string, error) {
	d, err := a.AddExternalApp(name, from, replace)
	return d.Path, err
}

func (s *appStore) remove(l Layout, name string) (string, error) {
	return apps.In(l.Apps()).Delete(name)
}

func (s *appStore) installed(id, name, path string) string {
	return fmt.Sprintf("Installed %s as the app %q (%s), not trusted.\nTrust it: "+product.Command+" apps trust %s", id, name, path, name)
}

func (s *appStore) Read(t *templates.Template, path, text string) error {
	d, err := apps.Parse(t.Name, text)
	if err != nil {
		return err
	}
	t.Describe(d.Description)
	t.Executables = []string{programs.Beside(path, d.Running), programs.Beside(path, d.Start), programs.Beside(path, d.Stop)}
	return nil
}

func (s *appStore) forget(a *App, name string) error { return a.forgetHolds(name) }

func ExternalAppInstallation(d apps.ExternalApp) Installation { return &appInstallation{d: d} }

func (a *App) AddExternalApp(name, from string, replace bool) (apps.ExternalApp, error) {
	return add(a, Apps, name, nil, replace, func() (apps.ExternalApp, error) { return apps.In(a.Layout.Apps()).Add(name, from, replace) })
}

func (a *App) ExternalApps() ([]apps.ExternalApp, []Broken, error) {
	installations, broken, err := a.installed(Apps)
	var out []apps.ExternalApp
	for _, x := range installations {
		out = append(out, x.(*appInstallation).d)
	}
	return out, broken, err
}

func (a *App) FindExternalApp(name string) (apps.ExternalApp, error) {
	x, err := a.find(Apps, name)
	if err != nil {
		return apps.ExternalApp{}, err
	}
	return x.(*appInstallation).d, nil
}

const scriptTimeout = 30 * time.Second

var appWait, appPoll = 20 * time.Second, 250 * time.Millisecond

func (a *App) installedApp(name, what string) (apps.ExternalApp, error) {
	d, err := a.FindExternalApp(name)
	if err != nil && !Apps.Exists(a.Layout, name) {
		return d, (&problem.Problem{What: what + ", which isn't installed", Fix: appInstallFix(name)}).Err()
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

func (e ExternalApp) state(a *App) (d apps.ExternalApp, p *problem.Problem, untrusted string) {
	d, err := a.FindExternalApp(e.name)
	var broken Broken
	switch {
	case err == nil:
	case !Apps.Exists(a.Layout, e.name):
		return d, &problem.Problem{What: "isn't installed", Fix: appInstallFix(e.name)}, ""
	case errors.As(err, &broken):
		return d, &problem.Problem{What: "doesn't load: " + broken.Err.Error()}, ""
	default:
		return d, &problem.Problem{What: "doesn't load: " + err.Error()}, ""
	}
	why, _, err := a.TrustProblem(ExternalAppInstallation(d))
	switch {
	case err != nil:
		return d, &problem.Problem{What: "doesn't load: " + err.Error()}, ""
	case why != "":
		return d, &problem.Problem{What: "isn't trusted (" + why + ")", Fix: product.Command + " apps trust " + e.name}, why
	}
	return d, nil, ""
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
	if i := slices.IndexFunc(list, func(t templates.Template) bool { return t.Form == Apps && t.Name == name }); i >= 0 {
		return &list[i]
	}
	return nil
}

type ExternalAppScript struct {
	Path     string `json:"path"`
	Checksum string `json:"checksum,omitempty" desc:"Checksum is its SHA-256 (trust is keyed to it), in a trust review."`
}

type AppView struct {
	Name          string             `json:"name"`
	Path          string             `json:"path,omitempty" desc:"Path is its app.yaml in the app's folders (absent while it isn't installed)."`
	Description   string             `json:"description,omitempty"`
	Source        string             `json:"source,omitempty" desc:"Source is its app.yaml as written (apps show)."`
	RunningScript *ExternalAppScript `json:"runningScript,omitempty" desc:"RunningScript, Start and Stop are the app's copies of the scripts that say whether it's running, open it and quit it; they run only once it's trusted."`
	Start         *ExternalAppScript `json:"start,omitempty"`
	Stop          *ExternalAppScript `json:"stop,omitempty"`
	Running       bool               `json:"running" desc:"Running is what its running script says; false while it isn't trusted, as its scripts run only once it is, and while RunningError says it gave no answer."`
	RunningError  string             `json:"runningError,omitempty" desc:"RunningError is why its running script gave no answer: it didn't finish in time, couldn't start, or exited with neither 0 (running) nor 1 (not running)."`
	Trusted       bool               `json:"trusted"`
	Untrusted     string             `json:"untrusted,omitempty"`
	Changes       []string           `json:"changes,omitempty" desc:"Changes since it was last trusted, in a trust review."`
	Problem       string             `json:"problem,omitempty" desc:"Problem is what keeps it from being opened: not installed, not loading, not trusted."`
	Fix           string             `json:"fix,omitempty" desc:"Fix is the command that fixes Problem, when there is one."`
	Off           bool               `json:"off,omitempty" desc:"Off is true, in what depends on it, when it's held closed while that\nruns rather than needed running."`
	By            []string           `json:"by,omitempty" desc:"By is what declares it for what depends on it, each named as a sentence\nwould name it (\"its plugin imcp\", \"its stream mail-watch\", or \"it\" for its own)."`
	TrustedToo    bool               `json:"trustedToo,omitempty" desc:"TrustedToo is true, in a trust review, when trusting what depends on\nit trusts it too: its scripts are then shown by checksum."`
	NeededBy      []string           `json:"neededBy,omitempty" desc:"NeededBy are the routines and streams that need it running, in apps list and show; it can't be deleted while one does."`
	HeldBy        []string           `json:"heldBy,omitempty" desc:"HeldBy are the runs holding it closed now, by routine: it isn't opened until they're done."`
	ReopenFailed  string             `json:"reopenFailed,omitempty" desc:"ReopenFailed says it was running before its holds and couldn't be opened again after them, and why; the scheduler tries again every 5 minutes until it runs."`
	ReopenFix     string             `json:"reopenFix,omitempty" desc:"ReopenFix is the command that fixes ReopenFailed."`
}

func (e ExternalApp) View(a *App) AppView {
	d, p, untrusted := e.state(a)
	v := AppView{Name: e.name, Path: d.Path, Description: d.Description, HeldBy: a.heldBy(e.name), Trusted: p == nil, Untrusted: untrusted}
	if d.Path != "" {
		v.RunningScript, v.Start, v.Stop = &ExternalAppScript{Path: d.Running}, &ExternalAppScript{Path: d.Start}, &ExternalAppScript{Path: d.Stop}
	}
	if p != nil && !e.installedWhenNeeded(a) {
		v.Problem, v.Fix = "it "+p.What, p.Fix
	}
	if p := a.reopenFailure(e.name); p != nil {
		v.ReopenFailed, v.ReopenFix = p.Text(), p.Fix
	}
	if v.Trusted {
		var err error
		if v.Running, err = a.running.Recent(d); err != nil {
			v.RunningError = err.Error()
		}
	}
	return v
}

func (a *App) ExternalAppTrust(name string) (AppView, Review, error) {
	d, err := a.FindExternalApp(name)
	if err != nil {
		return AppView{}, Review{}, err
	}
	review, err := a.Review(ExternalAppInstallation(d))
	if err != nil {
		return AppView{}, review, err
	}
	v, sums := ExternalApp{name}.View(a), review.Approval.ExternalApp
	v.RunningScript.Checksum, v.Start.Checksum, v.Stop.Checksum = sums.Running, sums.Start, sums.Stop
	v.Changes, v.Trusted = review.Changes, review.Trusted
	return v, review, nil
}

type ExternalApp struct{ name string }

func (e ExternalApp) Name() string { return e.name }

func (ExternalApp) outcome() runstatus.Outcome { return runstatus.OutcomeFailed }

func (e ExternalApp) untrusted(a *App) (string, error) {
	_, _, why := e.state(a)
	return why, nil
}

func (e ExternalApp) installedWhenNeeded(a *App) bool {
	return !Apps.Exists(a.Layout, e.name) && shippedApp(e.name) != nil
}

func (e ExternalApp) Unmet(a *App, off bool) *problem.Problem {
	_, p, _ := e.state(a)
	switch {
	case p == nil:
		return nil
	case off:
		return &problem.Problem{What: "holds the app " + e.name + " closed, which " + p.What, Fix: p.Fix}
	case e.installedWhenNeeded(a):
		return nil
	}
	return &problem.Problem{What: "needs the app " + e.name + ", which " + p.What, Fix: p.Fix}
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
	if t == nil || Apps.Exists(a.Layout, name) {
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
