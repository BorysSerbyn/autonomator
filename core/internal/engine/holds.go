package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

func (a *App) claimsOn(name string) *apps.Claims {
	c, _ := a.held().appClaims.LoadOrStore(name, apps.NewClaims())
	return c.(*apps.Claims)
}

func use(ctx context.Context, a *App, name string) (func(), error) {
	unguard, ok := a.claimsOn(name).TryGuard()
	if !ok {
		return nil, waitError{}
	}
	defer unguard()
	if by := a.reopenUnheld(ctx, name); len(by) > 0 {
		verb := "holds"
		if len(by) > 1 {
			verb = "hold"
		}
		return nil, waitError{fmt.Sprintf("waiting for %s: %s %s it closed", name, strings.Join(by, ", "), verb)}
	}
	return a.claimsOn(name).Use(), nil
}

func (a *App) hold(ctx context.Context, name string, c claim) (func(), error) {
	if !c.holds {
		return func() {}, nil
	}
	claims := a.claimsOn(name)
	unguard, ok := claims.TryGuard()
	if !ok {
		return nil, waitError{}
	}
	defer unguard()
	free, err := claims.Hold(c.by)
	if errors.Is(err, apps.ErrInUse) {
		return nil, waitError{"waiting for " + name + ": " + err.Error()}
	}
	if err := a.quitApp(ctx, name); err != nil {
		free()
		a.reopenUnheld(context.Background(), name)
		return nil, err
	}
	return func() {
		unguard, _ := claims.Guard(context.Background())
		defer unguard()
		free()
		a.reopenUnheld(context.Background(), name)
	}, nil
}

var reopenRetry = 5 * time.Minute

func (a *App) reopenUnheld(ctx context.Context, name string) []string {
	if by := a.claimsOn(name).Holders(); len(by) > 0 {
		return by
	}
	closed := a.closedRecord(name)
	if closed == nil {
		return nil
	}
	forget := func() { a.changeClosed(name, nil) }
	if !closed.WasRunning {
		forget()
		return nil
	}
	d, p, _ := ExternalApp{name}.state(a)
	if p == nil {
		if running, err := a.running.Check(ctx, d); err == nil && running {
			forget()
			return nil
		}
	}
	switch failed := closed.ReopenFailed; {
	case failed != nil && time.Since(failed.At) < reopenRetry:
	case p != nil:
		a.reopenFailed(name, said.T("it ", p.What))
	default:
		if err := a.openApp(ctx, name); err != nil {
			a.reopenFailed(name, reopenWhy(name, err))
		} else {
			forget()
		}
	}
	return nil
}

func reopenWhy(name string, err error) said.Text {
	text, worded := said.FromErr(err)
	if !worded.IsZero() {
		return worded
	}
	text = strings.TrimPrefix(text, name+": ")
	if rest, ok := strings.CutPrefix(text, name+"'s "); ok {
		text = "its " + rest
	} else if rest, ok := strings.CutPrefix(text, name+" "); ok {
		text = "it " + rest
	}
	return said.T(text)
}

func (a *App) reopenFailed(name string, why said.Text) {
	logf("apps: %s was running before its holds, and isn't reopened: %s", name, why)
	a.changeClosed(name, &closedApp{WasRunning: true, ReopenFailed: &reopenFailure{Why: why, At: time.Now()}})
}

func (a *App) reopenProblem(name string, why said.Text) problem.Problem {
	if len(why.Parts) > 0 {
		why.Parts[0].Text = strings.TrimPrefix(why.Parts[0].Text, "it ")
	}
	p := problem.Problem{On: ExternalApp{name}, What: said.T(name+" was running before its holds and couldn't be reopened: ", why), Fix: said.T(said.Cmd("apps", "open", name)), Severity: problem.Error}
	if _, now, _ := (ExternalApp{name}).state(a); now != nil {
		p.Fix = now.Fix
	}
	return p
}

func (a *App) reopenFailure(name string) *problem.Problem {
	closed := a.closedRecord(name)
	if closed == nil || closed.ReopenFailed == nil {
		return nil
	}
	p := a.reopenProblem(name, closed.ReopenFailed.Why)
	return &p
}

func recoverHolds(ctx context.Context, a *App) error {
	for _, name := range a.held().closedApps() {
		unguard, ok := a.claimsOn(name).TryGuard()
		if !ok {
			continue
		}
		a.reopenUnheld(ctx, name)
		unguard()
	}
	return nil
}

func (a *App) quitApp(ctx context.Context, name string) error {
	d, err := a.installedApp(name, said.T("it holds the app "+name+" closed"))
	if err != nil {
		return err
	}
	if err := a.appScriptsTrusted(d); err != nil {
		return err
	}
	running, err := a.running.Check(ctx, d)
	if err != nil {
		return wrapApp(name, err)
	}
	if a.closedRecord(name) == nil {
		a.changeClosed(name, &closedApp{WasRunning: running})
	}
	if !running {
		return nil
	}
	if err := d.RunScript(ctx, d.Stop, scriptTimeout); err != nil {
		return fmt.Errorf("%s's stop script failed: %w", name, err)
	}
	if !a.awaitApp(ctx, d, false) {
		return fmt.Errorf("%s is still running: its running script still said so %s after its stop script", name, appWait)
	}
	return nil
}

func (a *App) OpenExternalApp(ctx context.Context, name string) error {
	_, err := answeredBy[bool](ctx, a, &appOpenAsked{Name: name})
	return err
}

type appOpenAsked struct{ Name string }

func (q *appOpenAsked) answer(ctx context.Context, g *graph) (any, error) {
	a := g.current()
	claims := a.claimsOn(q.Name)
	unguard, err := claims.Guard(ctx)
	if err != nil {
		return nil, err
	}
	if by := claims.Holders(); len(by) > 0 {
		unguard()
		return nil, fmt.Errorf("%s is held closed by %s: it opens again when they're done", q.Name, strings.Join(by, ", "))
	}
	release := claims.Use()
	unguard()
	defer release()
	return true, a.openApp(ctx, q.Name)
}

func (a *App) forgetHolds(name string) error {
	return a.change(&appClosed{Name: name})
}

type closedApp struct {
	WasRunning   bool           `json:"wasRunning"`
	ReopenFailed *reopenFailure `json:"reopenFailed,omitempty"`
}

type reopenFailure struct {
	Why said.Text `json:"why"`
	At  time.Time `json:"at"`
}

type appClosed struct {
	Name   string
	Closed *closedApp
}

func (c *appClosed) Apply(g *graph) error {
	g.externalApp(c.Name).closed.Store(c.Closed)
	return nil
}

func (a *App) changeClosed(name string, closed *closedApp) {
	if err := a.change(&appClosed{Name: name, Closed: closed}); err != nil {
		logf("apps: %s: %v", name, err)
	}
}

func (a *App) closedRecord(name string) *closedApp { return a.held().externalApp(name).closed.Load() }

func (g *graph) externalApp(name string) *externalAppObject {
	return g.object(ExternalApp{name}).(*externalAppObject)
}

func (g *graph) closedApps() []string {
	var out []string
	for _, n := range g.of(ExternalApp{}.called()) {
		if o := n.(*externalAppObject); o.closed.Load() != nil {
			out = append(out, o.def.name)
		}
	}
	slices.Sort(out)
	return out
}
