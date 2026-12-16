package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	h := apps.HoldsOf(a.Layout.Locks(), name)
	if err := a.quitApp(ctx, h, name); err != nil {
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
	h := apps.HoldsOf(a.Layout.Locks(), name)
	if by := a.claimsOn(name).Holders(); len(by) > 0 {
		return by
	}
	wasRunning, closed := h.Record()
	if !closed {
		return nil
	}
	forget := func() {
		if err := h.ClearRecord(); err != nil {
			logf("apps: %s: %v", name, err)
		}
	}
	if !wasRunning {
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
	switch _, tried, failed := h.ReopenFailure(); {
	case failed && time.Since(tried) < reopenRetry:
	case p != nil:
		a.reopenFailed(h, name, said.T("it ", p.What))
	default:
		if err := a.openApp(ctx, name); err != nil {
			a.reopenFailed(h, name, reopenWhy(name, err))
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

func (a *App) reopenFailed(h apps.Holds, name string, why said.Text) {
	logf("apps: %s was running before its holds, and isn't reopened: %s", name, why)
	if err := errors.Join(h.WriteReopenFailure(why.String()), a.statusChanged()); err != nil {
		logf("apps: %s: %v", name, err)
	}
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
	stored, _, failed := apps.HoldsOf(a.Layout.Locks(), name).ReopenFailure()
	if !failed {
		return nil
	}
	var why said.Text
	if json.Unmarshal([]byte(stored), &why) != nil || why.IsZero() {
		why = said.T(stored)
	}
	p := a.reopenProblem(name, why)
	return &p
}

func recoverHolds(ctx context.Context, a *App) {
	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		unguard, ok := a.claimsOn(name).TryGuard()
		if !ok {
			continue
		}
		a.reopenUnheld(ctx, name)
		unguard()
	}
}

func (a *App) quitApp(ctx context.Context, h apps.Holds, name string) error {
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
	if _, closed := h.Record(); !closed {
		if err := h.WriteRecord(running); err != nil {
			return err
		}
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
	return apps.HoldsOf(a.Layout.Locks(), name).ClearRecord()
}
