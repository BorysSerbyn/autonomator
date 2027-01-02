package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

type appsClaimed struct {
	by        statustree.Node
	use, hold []*ExternalApp
}

func (c *appsClaimed) apps() []*ExternalApp { return append(slices.Clone(c.use), c.hold...) }

type appClaim struct {
	*appsClaimed
	holds bool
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
	for _, e := range c.apps() {
		if !g.theApp().shouldExist(e) {
			return errAppNotInstalled(e.name)
		}
	}
	for _, e := range c.use {
		if len(e.holders()) > 0 {
			return appBusy{App: e.name, HeldBy: e.holders()}
		}
	}
	for _, e := range c.hold {
		if e.used() {
			return appBusy{App: e.name}
		}
	}
	return nil
}

func (c *appsClaimed) apply(w state.Write, g *graph) error {
	if err := c.refused(g); err != nil {
		return err
	}
	now := time.Now()
	for _, e := range c.apps() {
		e.neededSince.Store(w, &now)
		holds := slices.Contains(c.hold, e)
		e.claims.Store(w, new(pointers[appClaim](append(e.claimsNow(), appClaim{c, holds}))))
		if holds && e.closed.Load() == nil {
			e.closed.Store(w, &closedApp{WasRunning: e.running.Load().says(true)})
		}
	}
	return nil
}

type appsReleased struct{ *appsClaimed }

func (c appsReleased) apply(w state.Write, _ *graph) error {
	for _, e := range c.apps() {
		left := slices.DeleteFunc(e.claimsNow(), func(cl appClaim) bool { return cl.appsClaimed == c.appsClaimed })
		e.claims.Store(w, new(pointers[appClaim](left)))
		if closed := e.closed.Load(); closed != nil && !closed.WasRunning && len(e.holders()) == 0 {
			e.closed.Store(w, nil)
		}
	}
	return nil
}

func (e *ExternalApp) claimsNow() []appClaim { return slices.Clone(e.claims.Load().each()) }

func (e *ExternalApp) holders() []string { return holdersIn(e.claims.Load()) }

func holdersIn(claims *pointers[appClaim]) []string {
	var out []string
	for _, c := range claims.each() {
		if c.holds && !slices.Contains(out, c.by.Name()) {
			out = append(out, c.by.Name())
		}
	}
	slices.Sort(out)
	return out
}

func (e *ExternalApp) claimed() bool { return len(e.claimsNow()) > 0 }

func (e *ExternalApp) used() bool {
	return slices.ContainsFunc(e.claimsNow(), func(c appClaim) bool { return !c.holds })
}

func heldText(name string, by []string) string {
	return name + " held closed by " + strings.Join(by, ", ")
}

type closedApp struct {
	WasRunning bool `json:"wasRunning"`
}

func errAppNotInstalled(name string) error { return fmt.Errorf("the app %s isn't installed", name) }

func (g *graph) externalApp(name string) *ExternalApp { return known(g, newExternalApp(name)) }

func (g *graph) externalApps(names []string) (kept []*ExternalApp, err error) {
	for _, name := range names {
		if e, ok := made(g, newExternalApp(name)); ok {
			kept = append(kept, e)
		} else {
			err = errors.Join(err, errAppNotInstalled(name))
		}
	}
	return kept, err
}

func (e *ExternalApp) belowTheApp() placeBelowTheApp {
	return amongTheAppsHeldClosed.onlyIf(e.closed.Load() != nil)
}
