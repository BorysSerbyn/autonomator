package engine

import (
	"maps"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type Plugin struct{ name string }

func (p Plugin) Name() string  { return p.name }
func (p Plugin) Named() string { return "its plugin " + p.name }

func (p Plugin) Unmet(_ *App, off bool) *problem.Problem {
	if off {
		return cantBeOff("is needed")
	}
	return nil
}

func (p Plugin) Dependencies(a *App) Dependencies {
	var ds Dependencies
	for _, id := range a.ServerPermissions(p.name) {
		ds.Add(Permission{id}, false)
	}
	ds.Add(SignIn{p.name, ""}, false)
	for _, app := range p.apps(a) {
		if len(app.Tools) == 0 {
			ds.Add(ExternalApp{app.Name}, app.Off)
		}
	}
	return ds
}

func (p Plugin) apps(a *App) []pluginapi.App {
	found, _ := a.Plugins.Find(p.name)
	return found.Apps
}

func pluginDependencies(a *App, r routines.Routine) Dependencies {
	var ds Dependencies
	for _, s := range a.Servers(r) {
		p := Plugin{s}
		ds.Add(p, false)
		for _, app := range p.apps(a) {
			if slices.ContainsFunc(app.Tools, func(t string) bool { return slices.Contains(r.Tools, t) }) {
				ds.Add(ExternalApp{app.Name}, app.Off)
			}
		}
	}
	return ds
}

type PluginView struct {
	Name        string          `json:"name"`
	Kind        string          `json:"kind" jsonschema:"enum=in-process,enum=remote,enum=local"`
	Description string          `json:"description,omitempty"`
	Endpoint    string          `json:"endpoint,omitempty" desc:"Endpoint is its URL or command, for an external plugin."`
	Permissions []string        `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it before its tools can work,\nas it declares them (routines that use it need them too)."`
	AccountOf   string          `json:"accountOf,omitempty" desc:"AccountOf is, for an account (a second sign-in of a plugin under a\nname of its own), the plugin it's an account of."`
	Apps        []pluginapi.App `json:"apps,omitempty" desc:"Apps are the apps it needs running, or turned off (off) while a run\nuses it; with tools, only routines allowed one of them need it."`
}

func (p Plugin) View(a *App) PluginView {
	v := PluginView{Name: p.name, Kind: "in-process", Permissions: a.ServerPermissions(p.name), AccountOf: a.Plugins.Accounts[p.name], Apps: p.apps(a)}
	if found, ok := a.Plugins.Find(p.name); ok {
		v.Description = found.Description
	}
	if spec, ok := a.Config.MCPServers[p.name]; ok {
		v.Kind, v.Endpoint = "local", spec.Command
		if config.Remote(spec) {
			v.Kind, v.Endpoint = "remote", spec.URL
		}
		if v.Description == "" {
			v.Description = spec.Description
		}
	}
	return v
}

func (a *App) PluginViews() []PluginView {
	names := map[string]bool{}
	for _, p := range a.Plugins.List {
		names[p.Name] = true
	}
	for name := range a.Config.MCPServers {
		names[name] = true
	}
	var out []PluginView
	for _, name := range slices.Sorted(maps.Keys(names)) {
		out = append(out, Plugin{name}.View(a))
	}
	return out
}
