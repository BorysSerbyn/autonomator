package engine

import (
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type RunConfig struct {
	occurrence.Trigger
	Timeout          time.Duration
	StandsAlone      bool
	CatchUpWindow    time.Duration
	WorkFolder       string
	Queued           bool
	UsesModel        bool
	DryRunsNeedTrust bool
	LLM              *LLMConfig
}

func (a *App) runConfig(d automations.Definition, chosen map[string]string) (RunConfig, error) {
	vals, err := d.With(chosen)
	if err != nil {
		return RunConfig{}, err
	}
	c := RunConfig{StandsAlone: vals.String(d.Key("each-run")) == settings.EachRunStandsAlone}
	if c.Timeout, err = vals.Duration(d.Key("timeout")); err != nil {
		return c, err
	}
	if c.CatchUpWindow, err = vals.Duration(d.Key("catch-up-window")); err != nil {
		return c, err
	}
	if d.Prompt != nil {
		lc, err := llmConfigFrom(a, d, vals)
		c.UsesModel, c.LLM, c.WorkFolder, c.Queued = true, &lc, lc.WorkFolder, lc.Queued
		if err != nil {
			return c, err
		}
	} else {
		c.WorkFolder, c.DryRunsNeedTrust = a.Layout.ProgramData(d.Name()), true
	}
	c.Trigger, err = triggerConfig(d, vals)
	return c, err
}

func (c RunConfig) Next(hook string, now time.Time) *time.Time {
	next, err := c.Schedule.Next(hook, now)
	if err != nil {
		return nil
	}
	at := next.At()
	return &at
}

func (c RunConfig) gapWindow() time.Duration {
	if !c.StandsAlone {
		return 0
	}
	return c.CatchUpWindow
}

func (g *graph) configurable(name string) (*automation, *automationDefinition, error) {
	def, err := g.app.readAutomation(name)
	return g.automation(name), def, err
}

func (n *automation) chosen() map[string]string {
	if m := n.settings.Load(); m != nil {
		return *m
	}
	return nil
}

func (n *automation) valuesOf(def *automationDefinition) (settings.Values, error) {
	return def.With(n.chosen())
}

func (n *automation) choose(change func(chosen map[string]string)) effect {
	now := map[string]string{}
	maps.Copy(now, n.chosen())
	change(now)
	if maps.Equal(now, n.chosen()) {
		return effect{}
	}
	n.settings.Store(&now)
	n.settle()
	return changed(n)
}

func (n *automation) remembered() memory.List {
	if m := n.memories.Load(); m != nil {
		return *m
	}
	return nil
}

func (n *automation) remember(now memory.List) effect {
	if slices.Equal(now, n.remembered()) {
		return effect{}
	}
	n.memories.Store(&now)
	n.settle()
	return changed(n)
}
