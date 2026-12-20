package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type appClaim struct {
	ID, By string
	Holds  bool
}

type appBusy struct {
	App    string
	HeldBy []string
}

func (e appBusy) Error() string {
	if len(e.HeldBy) == 0 {
		return "waiting for " + e.App + ": a run that needs it running is using it"
	}
	verb := "holds"
	if len(e.HeldBy) > 1 {
		verb = "hold"
	}
	return fmt.Sprintf("waiting for %s: %s %s it closed", e.App, strings.Join(e.HeldBy, ", "), verb)
}

func (c *appsClaimed) refused(g *graph) error {
	for _, name := range c.Use {
		if by := g.externalApp(name).holders(); len(by) > 0 {
			return appBusy{App: name, HeldBy: by}
		}
	}
	for _, name := range c.Hold {
		if g.externalApp(name).used() {
			return appBusy{App: name}
		}
	}
	return nil
}

func (c *appsClaimed) apply(g *graph) error {
	if err := c.refused(g); err != nil {
		return err
	}
	for _, name := range c.apps() {
		e := keep(g, newExternalApp(name))
		holds := slices.Contains(c.Hold, name)
		e.claims.Store(new(append(e.claimsNow(), appClaim{ID: c.ID, By: c.By, Holds: holds})))
		if r := e.running.Load(); holds && e.closed.Load() == nil {
			e.closed.Store(&closedApp{WasRunning: r != nil && *r})
		}
	}
	return nil
}

func (c *appsClaimed) changed(g *graph) []statustree.Node { return appNodes(g, c.apps()) }

type appsReleased struct {
	ID   string
	Apps []string
}

func (c *appsReleased) apply(g *graph) error {
	for _, name := range c.Apps {
		e := g.externalApp(name)
		e.claims.Store(new(slices.DeleteFunc(e.claimsNow(), func(cl appClaim) bool { return cl.ID == c.ID })))
		if closed := e.closed.Load(); closed != nil && !closed.WasRunning && len(e.holders()) == 0 {
			e.closed.Store(nil)
		}
	}
	return nil
}

func (c *appsReleased) changed(g *graph) []statustree.Node { return appNodes(g, c.Apps) }

func appNodes(g *graph, names []string) []statustree.Node {
	out := make([]statustree.Node, len(names))
	for i, name := range names {
		out[i] = g.externalApp(name)
	}
	return out
}

func (e *ExternalApp) claimsNow() []appClaim {
	if cs := e.claims.Load(); cs != nil {
		return slices.Clone(*cs)
	}
	return nil
}

func (e *ExternalApp) holders() []string {
	var out []string
	for _, c := range e.claimsNow() {
		if c.Holds && !slices.Contains(out, c.By) {
			out = append(out, c.By)
		}
	}
	slices.Sort(out)
	return out
}

func (e *ExternalApp) claimed() bool { return len(e.claimsNow()) > 0 }

func (e *ExternalApp) used() bool {
	return slices.ContainsFunc(e.claimsNow(), func(c appClaim) bool { return !c.Holds })
}

func heldText(name string, by []string) string {
	return name + " held closed by " + strings.Join(by, ", ")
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

func (c *appClosed) apply(g *graph) error {
	keep(g, newExternalApp(c.Name)).closed.Store(c.Closed)
	return nil
}

func (g *graph) externalApp(name string) *ExternalApp {
	e, _ := known(g, newExternalApp(name))
	return e
}

func (g *graph) closedApps() []*ExternalApp {
	return slices.DeleteFunc(allKept[*ExternalApp](g), func(e *ExternalApp) bool { return e.closed.Load() == nil })
}
