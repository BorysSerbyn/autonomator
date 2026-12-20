package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/files"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type definitions struct {
	remotes map[string]config.RemoteCore
	plugins []plugins.Plugin
}

type configUnread struct{ error }

func (e configUnread) Unwrap() error { return e.error }

func (a *App) definitions() (definitions, error) {
	cfg, err := files.Parsed(a.files, a.Layout.Config(), "config", func() (config.Config, error) {
		return config.Load(a.Layout.Config(), a.readFile)
	})
	if err != nil {
		return definitions{}, configUnread{err}
	}
	list, err := plugins.ListOf(cfg, a.builtin)
	if err != nil {
		return definitions{}, configUnread{err}
	}
	for i, p := range list {
		if p.InProcess != nil && p.InProcess.Dependencies != nil {
			list[i].Dependencies = slices.Concat(p.Dependencies, p.InProcess.Dependencies(a.host(p, plugins.Run{})))
		}
	}
	if _, err := a.savedSettings(); err != nil {
		return definitions{}, configUnread{err}
	}
	return definitions{remotes: cfg.Remotes, plugins: list}, nil
}

func (a *App) readFile(path string) ([]byte, error) {
	raw, _, err := a.files.Read(path)
	return raw, err
}

func (a *App) Settings() (settings.Values, error) {
	vals, err := files.Parsed(a.files, a.Layout.Config(), "settings", a.settingsWith(nil).Values)
	if err != nil {
		return vals, configUnread{err}
	}
	return vals, nil
}

func (a *App) settingsWith(defs []settings.Setting) settings.Store {
	return settings.Store{Path: a.Layout.Config(), Extra: defs, Read: a.readFile, From: a.savedSettings}
}

func (a *App) savedSettings() (map[string]any, error) {
	return files.Parsed(a.files, a.Layout.Config(), "saved settings", settings.Store{Path: a.Layout.Config(), Read: a.readFile}.Saved)
}

func (a *App) remotes() map[string]config.RemoteCore {
	d, _ := a.definitions()
	return d.remotes
}

func (a *App) plugins() []plugins.Plugin {
	d, _ := a.definitions()
	return slices.SortedFunc(slices.Values(d.plugins), func(x, y plugins.Plugin) int { return strings.Compare(x.Name, y.Name) })
}
