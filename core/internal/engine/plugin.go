package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type Plugin struct{ name string }

func (p Plugin) Name() string           { return p.name }
func (Plugin) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (p Plugin) Named() said.Text       { return said.T("its plugin " + p.name) }

type pluginState struct {
	name      string
	installed bool
}

func (p Plugin) read(a *App, _ bool) state {
	_, ok := a.Plugins.Find(p.name)
	return pluginState{p.name, ok}
}

func (s pluginState) unmet() *problem.Problem {
	if !s.installed {
		return &problem.Problem{What: said.T("no installed plugin or server provides " + s.name), Severity: problem.Error}
	}
	return nil
}

func (pluginState) problems() []problem.Problem { return nil }

func (Plugin) outcome() runstatus.Outcome { return "" }
func (Plugin) untrusted(*App) said.Text   { return said.Text{} }
func (Plugin) called() string             { return "plugin" }
func (p Plugin) describe(a *App, r *DependencyFacts) {
	v := p.view(a, dependents{})
	v.Dependencies = nil
	r.Plugin = &v
}

func (p Plugin) Dependencies(a *App) Dependencies {
	found, _ := a.Plugins.Find(p.name)
	ds := declared(found.Dependencies, func(tools []string) bool { return len(tools) == 0 })
	ds.Add(SignIn(p), false)
	return ds
}

func declared(list []pluginapi.Dependency, needed func(tools []string) bool) Dependencies {
	var ds Dependencies
	for _, d := range list {
		if !needed(d.Tools) {
			continue
		}
		switch {
		case d.Permission != "":
			ds.Add(Permission{d.Permission}, false)
		case d.Server != "":
			ds.Add(Plugin{d.Server}, false)
		default:
			ds.Add(ExternalApp{d.App}, d.TurnedOff)
		}
	}
	return ds
}

func pluginDependencies(a *App, r prompts.Prompt) Dependencies {
	var ds Dependencies
	for _, s := range r.Servers {
		ds.Add(Plugin{s}, false)
		found, _ := a.Plugins.Find(s)
		ds = append(ds, declared(found.Dependencies, func(tools []string) bool {
			return slices.ContainsFunc(tools, func(t string) bool { return slices.Contains(r.Tools, t) })
		})...)
	}
	return ds
}

func PluginViewOf(p pluginapi.Plugin) PluginFacts {
	v := PluginFacts{Name: p.Name, Description: p.Description}
	switch spec := p.External; {
	case spec != nil && config.Remote(*spec):
		v.Kind, v.Endpoint = "remote", spec.URL
	case spec != nil:
		v.Kind, v.Endpoint = "local", spec.Command
	case p.InProcess != nil:
		v.Kind = "in-process"
	}
	return v
}

func (p Plugin) view(a *App, users dependents) PluginFacts {
	found, _ := a.Plugins.Find(p.name)
	v := PluginViewOf(found.Plugin)
	v.Name, v.AccountOf, v.Dependents = p.name, found.AccountOf, users.on(p)
	v.Dependencies = a.dependencyRows(p.Dependencies(a).walk(a))
	return v
}

func (a *App) PluginView(name string) PluginFacts { return Plugin{name}.view(a, a.dependents()) }

func (a *App) PluginViews() []PluginFacts {
	list := slices.SortedFunc(slices.Values(a.Plugins.List), func(x, y plugins.Plugin) int { return strings.Compare(x.Name, y.Name) })
	users := a.dependents()
	out := make([]PluginFacts, 0, len(list))
	for _, p := range list {
		out = append(out, Plugin{p.Name}.view(a, users))
	}
	return out
}
