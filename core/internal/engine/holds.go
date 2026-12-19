package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
)

func (a *App) claimsOn(name string) *apps.Claims {
	return keep(a.graph, newExternalApp(name)).claimed()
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
	e := a.graph.externalApp(name)
	d, p := e.state()
	if p != nil {
		return nil
	}
	if running, err := a.graph.externalApp(d.Name()).checks.Check(ctx, d); err == nil && running {
		forget()
		return nil
	}
	if e.retryLater() {
		return nil
	}
	if a.openApp(ctx, name) == nil {
		forget()
	}
	return nil
}

func openWhy(name string, err error) said.Text {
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

func (a *App) quitApp(ctx context.Context, name string) error {
	d, err := a.installedApp(name, said.T("it holds the app "+name+" closed"))
	if err != nil {
		return err
	}
	if err := a.appScriptsTrusted(d); err != nil {
		return err
	}
	running, err := a.graph.externalApp(d.Name()).checks.Check(ctx, d)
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

func (a *App) openUnheld(ctx context.Context, name string) error {
	claims := a.claimsOn(name)
	unguard, err := claims.Guard(ctx)
	if err != nil {
		return err
	}
	if by := claims.Holders(); len(by) > 0 {
		unguard()
		return fmt.Errorf("%s is held closed by %s: it opens again when they're done", name, strings.Join(by, ", "))
	}
	release := claims.Use()
	unguard()
	defer release()
	return a.openApp(ctx, name)
}

func (a *App) forgetHolds(name string) error {
	return a.change(&appClosed{Name: name})
}

type closedApp struct {
	WasRunning bool `json:"wasRunning"`
}

type appClosed struct {
	Name   string
	Closed *closedApp
}

func (c *appClosed) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.externalApp(c.Name)}
}

func (c *appClosed) Apply(g *graph) error {
	keep(g, newExternalApp(c.Name)).closed.Store(c.Closed)
	return nil
}

func (a *App) changeClosed(name string, closed *closedApp) {
	if err := a.change(&appClosed{Name: name, Closed: closed}); err != nil {
		logf("apps: %s: %v", name, err)
	}
}

func (a *App) closedRecord(name string) *closedApp { return a.graph.externalApp(name).closed.Load() }

func (g *graph) externalApp(name string) *ExternalApp {
	e, _ := known(g, newExternalApp(name))
	return e
}

func (g *graph) closedApps() []*ExternalApp {
	return slices.DeleteFunc(allKept[*ExternalApp](g), func(e *ExternalApp) bool { return e.closed.Load() == nil })
}
