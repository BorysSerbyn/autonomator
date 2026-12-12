package engine

import (
	"time"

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

func (a *App) RunConfig(x *Routine) (RunConfig, error) {
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Values()
	if err != nil {
		return RunConfig{}, err
	}
	return x.config(a, vals)
}

func (h *Routine) config(a *App, vals settings.Values) (RunConfig, error) {
	c := RunConfig{Enabled: vals.Bool(h.key("enabled")), StandsAlone: vals.String(h.key("each-run")) == settings.EachRunStandsAlone}
	var err error
	if c.Timeout, err = vals.Duration(h.key("timeout")); err != nil {
		return c, err
	}
	if c.CatchUpWindow, err = vals.Duration(h.key("catch-up-window")); err != nil {
		return c, err
	}
	if err := h.action.config(a, vals, h.Store().data(a.Layout, h.Name()), &c); err != nil {
		return c, err
	}
	c.Trigger, err = h.trigger.config(vals, h.key)
	return c, err
}

func (c RunConfig) Next(routine string, now time.Time) *time.Time {
	if !c.Enabled {
		return nil
	}
	next, err := c.Schedule.Next(routine, now)
	if err != nil {
		return nil
	}
	at := next.At()
	return &at
}

func (c RunConfig) kept() time.Duration {
	if !c.StandsAlone {
		return 0
	}
	return c.CatchUpWindow
}
