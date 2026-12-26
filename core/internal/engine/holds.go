package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"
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
		if e := g.externalApp(name); e != nil && len(e.holders()) > 0 {
			return appBusy{App: name, HeldBy: e.holders()}
		}
	}
	for _, name := range c.Hold {
		if e := g.externalApp(name); e != nil && e.used() {
			return appBusy{App: name}
		}
	}
	return nil
}

func (c *appsClaimed) apply(g *graph) (effect, error) {
	if err := c.refused(g); err != nil {
		return effect{}, err
	}
	apps, err := g.externalApps(c.apps())
	if err != nil {
		return effect{}, err
	}
	did := changed()
	for _, e := range apps {
		holds := slices.Contains(c.Hold, e.name)
		e.claims.Store(new(append(e.claimsNow(), appClaim{ID: c.ID, By: c.By, Holds: holds})))
		if r := e.running.Load(); holds && e.closed.Load() == nil {
			e.closed.Store(&closedApp{WasRunning: r != nil && *r})
		}
		did.nodes = append(did.nodes, e)
	}
	return did, nil
}

type appsReleased struct {
	ID   string
	Apps []string
}

func (c *appsReleased) apply(g *graph) (effect, error) {
	did := changed()
	apps, _ := g.externalApps(c.Apps)
	for _, e := range apps {
		did.nodes = append(did.nodes, e)
		e.claims.Store(new(slices.DeleteFunc(e.claimsNow(), func(cl appClaim) bool { return cl.ID == c.ID })))
		if closed := e.closed.Load(); closed != nil && !closed.WasRunning && len(e.holders()) == 0 {
			e.closed.Store(nil)
		}
	}
	return did, nil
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

type closedApp struct {
	WasRunning bool `json:"wasRunning"`
}

func (g *graph) externalApp(name string) *ExternalApp { return known(g, newExternalApp(name)) }

func (g *graph) externalApps(names []string) (kept []*ExternalApp, err error) {
	for _, name := range names {
		if e, ok := made(g, newExternalApp(name)); ok {
			kept = append(kept, e)
		} else {
			err = errors.Join(err, fmt.Errorf("the app %s isn't installed", name))
		}
	}
	return kept, err
}

func (g *graph) closedApps() []*ExternalApp {
	return slices.DeleteFunc(all[*ExternalApp](g), func(e *ExternalApp) bool { return e.closed.Load() == nil })
}
