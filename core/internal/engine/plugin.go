package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type Plugin struct{ name string }

func (p Plugin) Name() string  { return p.name }
func (p Plugin) Named() string { return "its plugin " + p.name }

func (p Plugin) Unmet(a *App, _ bool) *problem.Problem {
	if _, ok := a.Plugins.Find(p.name); !ok {
		return &problem.Problem{What: "uses " + p.name + ", which no installed plugin or server provides"}
	}
	return nil
}

func (p Plugin) Dependencies(a *App) Dependencies {
	found, _ := a.Plugins.Find(p.name)
	var ds Dependencies
	for _, id := range permissions.Sorted(found.Permissions) {
		ds.Add(Permission{id}, false)
	}
	ds.Add(SignIn(p), false)
	for _, app := range found.Apps {
		if len(app.Tools) == 0 {
			ds.Add(ExternalApp{app.Name}, app.Off)
		}
	}
	for _, used := range a.uses(found) {
		ds.Add(Plugin{used}, false)
	}
	return ds
}

func (a *App) uses(p pluginapi.Plugin) []string {
	if p.InProcess == nil || p.InProcess.Uses == nil {
		return nil
	}
	return slices.DeleteFunc(p.InProcess.Uses(a.host(p, plugins.Run{})), func(s string) bool { return s == "" || s == p.Name })
}

func pluginDependencies(a *App, r routines.Routine) Dependencies {
	var ds Dependencies
	for _, s := range r.Servers {
		ds.Add(Plugin{s}, false)
		found, _ := a.Plugins.Find(s)
		for _, app := range found.Apps {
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

func (a *App) PluginViews() []PluginView {
	list := slices.SortedFunc(slices.Values(a.Plugins.List), func(x, y pluginapi.Plugin) int { return strings.Compare(x.Name, y.Name) })
	out := make([]PluginView, 0, len(list))
	for _, p := range list {
		v := PluginView{Name: p.Name, Kind: "in-process", Description: p.Description, Permissions: permissions.Sorted(p.Permissions),
			AccountOf: a.Plugins.AccountOf(p.Name), Apps: p.Apps}
		if spec := p.External; spec != nil {
			v.Kind, v.Endpoint = "local", spec.Command
			if config.Remote(*spec) {
				v.Kind, v.Endpoint = "remote", spec.URL
			}
		}
		out = append(out, v)
	}
	return out
}
