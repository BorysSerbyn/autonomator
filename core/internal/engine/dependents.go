package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
)

type describer interface {
	describe(a *App, n node, v *DependenciesView)
}

const ownProgram = "its program"

func phrases(by []problem.Named) []string {
	out := make([]string, len(by))
	for i, d := range by {
		out[i] = ownProgram
		if d != nil {
			out[i] = d.Named()
		}
	}
	return out
}

type DependenciesView struct {
	Permissions []PermissionView "json:\"permissions,omitempty\" desc:\"Permissions are what the OS must allow it before it works: its own,\\nits plugins' and its stream's, each with what declares it and what the\\nscheduler last found (`permissions request <permission>` asks for\\none); while one isn't granted it doesn't run. Absent when none.\""
	Apps        []AppView        `json:"apps,omitempty" desc:"Apps are the apps it needs running, or held closed (off) while it\nruns, each with what declares it; a run opens or quits them first.\nAbsent when none."`
	SignIns     []SignInView     `json:"signIns,omitempty" desc:"SignIns are the sign-ins it still needs before it works: its plugins',\nits own secrets' and its stream's."`
}

func (a *App) dependenciesView(ns []node) DependenciesView {
	var v DependenciesView
	for _, n := range ns {
		if d, ok := n.Dependency.(describer); ok {
			d.describe(a, n, &v)
		}
	}
	slices.SortStableFunc(v.Permissions, func(x, y PermissionView) int {
		return permissions.Index(x.Permission) - permissions.Index(y.Permission)
	})
	return v
}

type dependents map[row][]string

func (a *App) dependents() (dependents, error) {
	installations, err := a.installations()
	out := dependents{}
	for _, x := range installations {
		for _, n := range x.Dependencies(a).walk(a) {
			out[n.row] = append(out[n.row], x.Name())
		}
	}
	for r := range out {
		slices.Sort(out[r])
	}
	return out, err
}

func (d dependents) of(thing Dependency, off bool) []string { return d[row{thing, off}] }

func (p Permission) describe(a *App, n node, v *DependenciesView) {
	pv := p.View(a)
	pv.By = phrases(n.by)
	v.Permissions = append(v.Permissions, pv)
}

type PermissionReport struct {
	CheckedAt   *time.Time       `json:"checkedAt,omitempty" desc:"CheckedAt is when the scheduler last checked (absent: never, so every\nstate is not-checked)."`
	Permissions []PermissionView `json:"permissions"`
}

func (a *App) PermissionReport(all bool) (PermissionReport, error) {
	users, err := a.dependents()
	if err != nil {
		return PermissionReport{}, err
	}
	state := a.PermissionState()
	out := PermissionReport{Permissions: []PermissionView{}}
	if state != nil {
		at := state.CheckedAt
		out.CheckedAt = &at
	}
	for _, info := range permissions.All {
		used := users.of(Permission{info.Name}, false)
		if len(used) == 0 && !all {
			continue
		}
		v := Permission{info.Name}.View(a)
		v.NeededBy = used
		out.Permissions = append(out.Permissions, v)
	}
	return out, nil
}

func (e ExternalApp) describe(a *App, n node, v *DependenciesView) {
	av := e.View(a)
	av.Off, av.By = n.Off, phrases(n.by)
	v.Apps = append(v.Apps, av)
}

func (s SignIn) describe(a *App, _ node, v *DependenciesView) {
	if sv := s.View(a); s.Unmet(a, false) != nil && !slices.Contains(v.SignIns, sv) {
		v.SignIns = append(v.SignIns, sv)
	}
}
