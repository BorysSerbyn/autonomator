package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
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
	d, state, why := a.appState(name)
	if state == appReady {
		if running, err := a.running.Check(ctx, d); err == nil && running {
			forget()
			return nil
		}
	}
	switch _, tried, failed := h.ReopenFailure(); {
	case failed && time.Since(tried) < reopenRetry:
	case state != appReady:
		a.reopenFailed(h, name, appStateText(state, why))
	default:
		if err := a.openApp(ctx, name); err != nil {
			a.reopenFailed(h, name, err.Error())
		} else {
			forget()
		}
	}
	return nil
}

func (a *App) reopenFailed(h apps.Holds, name, why string) {
	why = strings.TrimPrefix(why, name+": ")
	if rest, ok := strings.CutPrefix(why, name+"'s "); ok {
		why = "its " + rest
	} else if rest, ok := strings.CutPrefix(why, name+" "); ok {
		why = "it " + rest
	}
	logf("apps: %s was running before its holds, and isn't reopened: %s", name, why)
	first, err := h.WriteReopenFailure(why)
	if err != nil {
		logf("apps: %s: %v", name, err)
	}
	if !first {
		return
	}
	p := a.reopenProblem(name, why)
	n := notifications.Notification{Kind: notifications.KindApp, Title: name + " couldn't be reopened",
		Body: problem.Capitalize(p.Text()) + "."}
	if p.Fix != "" {
		n.Body += " Fix: " + p.Fix
	}
	if _, err := addNotification(a.Layout, n, time.Now()); err != nil {
		logf("apps: %s: %v", name, err)
	}
}

func (a *App) reopenProblem(name, why string) problem.Problem {
	p := problem.Problem{What: "was running before its holds and couldn't be reopened: " + strings.TrimPrefix(why, "it "),
		Fix: product.Command + " apps open " + name}
	if _, state, now := a.appState(name); state != appReady {
		p.Fix = appProblem("", name, state, now).Fix
	}
	return p
}

func (a *App) reopenFailure(name string) *problem.Problem {
	why, _, failed := apps.HoldsOf(a.Layout.Locks(), name).ReopenFailure()
	if !failed {
		return nil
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
	d, err := a.installedApp(name, "it holds the app "+name+" closed")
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

var forgetHolds = forgetter{left: "but not whether it was running before its holds", forget: func(a *App, d deletion) error {
	if d.store != externalAppStore {
		return nil
	}
	return apps.HoldsOf(a.Layout.Locks(), d.name).ClearRecord()
}}
