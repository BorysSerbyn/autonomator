package engine

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

func recordDependencies(a *App, pl *pipeline, now time.Time) {
	changed, err := recordUnmet(a)
	if err != nil {
		logf("dependencies: %v", err)
	}
	if len(changed) == 0 {
		return
	}
	logf("dependencies: changed for %s; their health starts afresh", strings.Join(changed, ", "))
	pl.runner.ClearErrors(changed)
	if err := a.change(&healthReset{Names: changed, At: now}); err != nil {
		logf("run status: %v", err)
	}
}

func recordUnmet(a *App) ([]string, error) {
	unmet := map[string][]string{}
	all, _ := a.installations()
	for _, x := range all {
		unmet[x.Name()] = []string{}
		blocked := map[problem.Thing]bool{}
		for _, p := range a.held().unmet(x.Dependencies(a)) {
			blocked[p.On] = true
		}
		for _, n := range x.Dependencies(a).walk(a) {
			if blocked[n.Dependency] {
				unmet[x.Name()] = append(unmet[x.Name()], unmetKey(n.Name(), n.Off))
			}
		}
	}
	var before map[string][]string
	if b, err := os.ReadFile(a.Layout.Unmet()); err == nil {
		_ = json.Unmarshal(b, &before)
	}
	var changed []string
	for name, now := range unmet {
		if was, ok := before[name]; ok && !slices.Equal(was, now) {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	return changed, atomicfile.WriteJSON(a.Layout.Unmet(), unmet)
}

func unmetKey(name string, off bool) string {
	if off {
		return name + " off"
	}
	return name
}

type healthReset struct {
	Names []string
	At    time.Time
}

func (c *healthReset) Apply(g *graph) error {
	for _, name := range c.Names {
		if x, err := g.automationNamed(name); err == nil {
			x.changeRuns(func(r *runstatus.Ran) { r.HealthResetAt = &c.At })
		}
	}
	return nil
}
