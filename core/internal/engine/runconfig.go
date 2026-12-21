package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type RunConfig struct {
	occurrence.Trigger
	Enabled          bool
	Timeout          time.Duration
	StandsAlone      bool
	CatchUpWindow    time.Duration
	WorkFolder       string
	Queued           bool
	UsesModel        bool
	DryRunsNeedTrust bool
	LLM              *LLMConfig
}

func (a *App) runConfig(d automations.Definition) (RunConfig, error) {
	vals, err := a.settingsWith(d.Settings()).Values()
	if err != nil {
		return RunConfig{}, err
	}
	c := RunConfig{Enabled: vals.Bool(d.Key("enabled")), StandsAlone: vals.String(d.Key("each-run")) == settings.EachRunStandsAlone}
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
		c.WorkFolder, c.DryRunsNeedTrust = a.Layout.in(d.Stored.Data, d.Name()), true
	}
	c.Trigger, err = triggerConfig(d, vals)
	return c, err
}

func (c RunConfig) Next(hook string, now time.Time) *time.Time {
	if !c.Enabled {
		return nil
	}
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
