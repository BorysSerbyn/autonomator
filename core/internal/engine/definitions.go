package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type definitions struct {
	remotes  map[string]config.RemoteCore
	plugins  []plugins.Plugin
	settings map[string]any
}

func (a *App) definitions() (definitions, error) {
	cfg, err := config.Load(a.Layout.Config())
	if err != nil {
		return definitions{}, err
	}
	list, err := plugins.ListOf(cfg, a.builtin)
	if err != nil {
		return definitions{}, err
	}
	for i, p := range list {
		if p.InProcess != nil && p.InProcess.Dependencies != nil {
			list[i].Dependencies = slices.Concat(p.Dependencies, p.InProcess.Dependencies(a.host(p, plugins.Run{})))
		}
	}
	saved, err := (settings.Store{Path: a.Layout.Config()}).Saved()
	return definitions{remotes: cfg.Remotes, plugins: list, settings: saved}, err
}
