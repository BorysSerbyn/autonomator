package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type definitions struct {
	remotes map[string]config.RemoteCore
	plugins []plugins.Plugin
}

func (a *App) definitions() (definitions, error) {
	cfg, err := config.Load(a.Layout.Config(), a.readFile)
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
	_, err = a.settingsWith(nil).Saved()
	return definitions{remotes: cfg.Remotes, plugins: list}, err
}

func (a *App) readFile(path string) ([]byte, error) {
	raw, _, err := a.files.Read(path)
	return raw, err
}

func (a *App) Settings() (settings.Values, error) {
	return a.settingsWith(nil).Values()
}

func (a *App) settingsWith(defs []settings.Setting) settings.Store {
	return settings.Store{Path: a.Layout.Config(), Extra: defs, Read: a.readFile}
}

func (a *App) remotes() map[string]config.RemoteCore {
	d, _ := a.definitions()
	return d.remotes
}

func (a *App) plugins() []plugins.Plugin {
	d, _ := a.definitions()
	return slices.SortedFunc(slices.Values(d.plugins), func(x, y plugins.Plugin) int { return strings.Compare(x.Name, y.Name) })
}
