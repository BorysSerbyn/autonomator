package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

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

func use(ctx context.Context, a *App, name string) (func(), *os.File, error) {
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

func (a *App) hold(ctx context.Context, name string, c claim) (func(), *os.File, error) {
	if !c.holds {
		return func() {}, nil, nil
	}
	h := apps.HoldsOf(a.Layout.Locks(), name)
	unguard, err := guardOrWait(h)
	if err != nil {
		return nil, nil, err
	}
	defer unguard()
	f, free, err := h.Hold(c.by)
	switch {
	case errors.Is(err, apps.ErrInUse):
		return nil, nil, waitError{"waiting for " + name + ": " + err.Error()}
	case errors.Is(err, filelock.ErrHeld):
		return nil, nil, waitError{}
	case err != nil:
		return nil, nil, err
	}
	if err := a.quitApp(ctx, h, name); err != nil {
		free()
		a.reopenUnheld(context.Background(), name)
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

var reopenRetry = 5 * time.Minute

func (a *App) reopenUnheld(ctx context.Context, name string) []string {
	h := apps.HoldsOf(a.Layout.Locks(), name)
	if by := h.Holders(); len(by) > 0 {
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
	first, err := h.WriteReopenFailure(why.String())
	if err != nil {
		logf("apps: %s: %v", name, err)
	}
	if !first {
		return
	}
	p := a.reopenProblem(name, why)
	n := notifications.Notification{Source: notifications.SourceSystem, Title: name + " couldn't be reopened", Body: reopenBody(p).String()}
	if _, err := addNotification(a.Layout, n, time.Now); err != nil {
		logf("apps: %s: %v", name, err)
	}
}

func reopenBody(p problem.Problem) said.Text {
	body := p.What
	if len(body.Parts) > 0 {
		body.Parts[0].Text = words.Capitalize(body.Parts[0].Text)
	}
	if p.Fix.IsZero() {
		return said.T(body, ".")
	}
	return said.T(body, ". Fix: ", p.Fix)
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
	h := apps.HoldsOf(a.Layout.Locks(), name)
	unguard, err := guardWhenFree(ctx, h)
	if err != nil {
		return err
	}
	if by := h.Holders(); len(by) > 0 {
		unguard()
		return fmt.Errorf("%s is held closed by %s: it opens again when they're done", name, strings.Join(by, ", "))
	}
	_, release, err := h.Use()
	unguard()
	if err != nil {
		return err
	}
	defer release()
	return a.openApp(ctx, name)
}

func (a *App) forgetHolds(name string) error {
	return apps.HoldsOf(a.Layout.Locks(), name).ClearRecord()
}
