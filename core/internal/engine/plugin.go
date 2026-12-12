package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

const pluginKind = "plugin"

type Plugin struct{ name, tools string }

func (p Plugin) Name() string            { return p.name }
func (p Plugin) Declarer() DependentView { return DependentView{Kind: pluginKind, Name: p.name} }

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
	if found, ok := a.Plugins.Find(p.name); ok {
		for _, app := range found.Apps {
			if p.uses(app) {
				ds.Add(ExternalApp{app.Name}, app.Off)
			}
		}
	}
	return ds
}

func (p Plugin) uses(app pluginapi.App) bool {
	tools := strings.Split(p.tools, "\n")
	return len(app.Tools) == 0 || slices.ContainsFunc(tools, func(t string) bool { return slices.Contains(app.Tools, t) })
}
