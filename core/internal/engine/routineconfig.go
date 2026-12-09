package engine

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

// RunConfig is the settings every routine has, whatever its kind: when it
// runs, for how long, and how the shared machinery treats its runs.
type RunConfig struct {
	Enabled          bool
	Schedule         string
	Staleness        time.Duration
	Timeout          time.Duration
	StandsAlone      bool
	CatchUpWindow    time.Duration
	WorkFolder       string
	Queued           bool
	UsesModel        bool
	DryRunsNeedTrust bool
	Rate             int
}

// RoutineConfig is an LLM routine's effective settings: its file's autonomator.*
// values, overridden by settings (routines.<name>.<field>).
type RoutineConfig struct {
	RunConfig
	Effort       string
	Folder       string
	SaveSession  bool
	BuiltinTools []string
	Params       map[string]any
}

// RunConfig is the settings x has whatever its kind.
func (a *App) RunConfig(x *Hook) (RunConfig, error) {
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Values()
	if err != nil {
		return RunConfig{}, err
	}
	return x.config(a, vals)
}

// RoutineConfig resolves an LLM routine's effective settings.
func (a *App) RoutineConfig(r routines.Routine) (RoutineConfig, error) {
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: r.Settings()}).Values()
	if err != nil {
		return RoutineConfig{RunConfig: RunConfig{UsesModel: true}}, err
	}
	c, err := baseConfig(vals, r.Key)
	if err != nil {
		return RoutineConfig{RunConfig: c}, err
	}
	rc, err := a.llmConfig(r, vals, c)
	if err != nil {
		return rc, err
	}
	return rc, clock{}.config(vals, r.Key, &rc.RunConfig)
}

func baseConfig(vals settings.Values, key func(string) string) (RunConfig, error) {
	c := RunConfig{Enabled: vals.Bool(key("enabled")), StandsAlone: vals.String(key("each-run")) == settings.EachRunStandsAlone}
	var err error
	if c.Timeout, err = vals.Duration(key("timeout")); err != nil {
		return c, err
	}
	c.CatchUpWindow, err = vals.Duration(key("catch-up-window"))
	return c, err
}

func (a *App) llmConfig(r routines.Routine, vals settings.Values, base RunConfig) (RoutineConfig, error) {
	c := RoutineConfig{RunConfig: base}
	c.UsesModel = true
	key := r.Key
	c.Effort = vals.String(key("effort"))
	if folder := vals.String(key("folder")); folder != "" {
		var err error
		if c.Folder, err = settings.ExpandPath(folder); err != nil {
			return c, err
		}
		if !filepath.IsAbs(c.Folder) {
			return c, fmt.Errorf("%s %q: use an absolute path (or one starting with ~/)", key("folder"), folder)
		}
	}
	for name := range r.Plugins {
		if p, ok := a.Plugins.InProcess(name); !ok || !p.InProcess.RoutineSection {
			return c, fmt.Errorf("autonomator.plugins.%s: the %s plugin takes no settings from routines", name, name)
		}
	}
	c.SaveSession = vals.String(key("session")) == "save"
	c.WorkFolder = c.Folder
	if c.SaveSession && c.Folder == "" {
		c.WorkFolder = a.Layout.SessionFolder(r.Name)
	}
	c.BuiltinTools = vals.List(key("builtinTools"))
	c.Queued = vals.String(key("concurrency")) != "parallel"
	c.Params = map[string]any{}
	for _, p := range r.Params {
		v := vals.Value(key("params." + p.Name))
		if v == nil {
			return c, fmt.Errorf("parameter %q needs a value: "+product.Command+" settings set routines.%s.params.%s <value>", p.Name, r.Name, p.Name)
		}
		c.Params[p.Name] = v
	}
	return c, nil
}
