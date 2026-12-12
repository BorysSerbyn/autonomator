package engine

import (
	"cmp"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type ProgramInfo struct {
	Executable string          `json:"executable" desc:"Executable is the app's copy, the one that runs."`
	Checksum   string          `json:"checksum,omitempty" desc:"Checksum is the executable's SHA-256 (trust is keyed to it)."`
	Args       []string        `json:"args"`
	Writes     bool            `json:"writes" desc:"Writes is whether it can change anything: a dry run passes it\n--dry-run; one that doesn't write runs as it is."`
	Secrets    []ProgramSecret `json:"secrets"`
}

type ProgramSecret struct {
	Name   string `json:"name"`
	Env    string `json:"env" desc:"Env is the environment variable it's passed as."`
	Stored bool   `json:"stored"`
}

func (a *App) ProgramInfo(p programs.Program) *ProgramInfo {
	info := &ProgramInfo{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecret{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	for _, s := range p.Secrets {
		stored, _ := a.signInSet().IsStored(installationSecret(p.Kind, p.Name, s))
		info.Secrets = append(info.Secrets, ProgramSecret{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
}

type HookView struct {
	Readiness   Readiness
	Entry       runstatus.Routine
	Permissions []PermissionDependency
	Program     *ProgramInfo
	Trusted     bool
	Untrusted   string
	TurnOn      bool
	On          *hooks.On
	Batch       bool
	Apps        []AppDependency
}

func (a *App) HookView(x *Hook, status *runstatus.Status) HookView {
	all, action := x.walk(a)
	needed, _ := appsIn(action)
	f := HookView{Readiness: a.assess(x, all, action), Entry: status.Entry(x.Name()), Permissions: a.permissionsIn(x, all),
		TurnOn: a.needsTurnOn(x, all), Apps: a.appDependencies(needed)}
	if f.Readiness.ConfigErr == nil && f.Readiness.TrustErr == nil {
		f.Untrusted = cmp.Or(f.Readiness.Untrusted, untrustedDependency(f.Readiness.Problems))
		f.Trusted = f.Untrusted == ""
	}
	if p := x.Program(); p != nil {
		f.Program = a.ProgramInfo(*p)
	}
	if x.IsHook() {
		if ap, _ := a.Approval(x); ap.Trigger != nil {
			f.On, f.Batch = a.labeledOn(ap.Trigger), ap.Trigger.Batch
		}
	}
	return f
}

func (a *App) labeledOn(t *trust.Trigger) *hooks.On {
	if t == nil {
		return nil
	}
	on := a.LabeledOn(hooks.On{Stream: t.Stream, Type: t.Type})
	return &on
}

type StreamView struct {
	Program     *ProgramInfo
	Enabled     bool
	Trusted     bool
	Untrusted   string
	Hooks       []string
	Events      []StreamEvent
	Hint        string
	State       *streams.StreamState
	Permissions []PermissionDependency
	Apps        []AppDependency
	Held        string
}

func (a *App) StreamViews(ws []streams.Stream) []StreamView {
	hooksOn, states := a.HooksOn(), a.StreamStates()
	out := make([]StreamView, 0, len(ws))
	for _, w := range ws {
		x, on := StreamInstallation(w), hooksOn[w.Name]
		ns := x.Dependencies(a).walk(a)
		needed, _ := appsIn(ns)
		f := StreamView{Program: a.ProgramInfo(w.Program), Hooks: []string{}, Permissions: a.permissionsIn(x, ns), State: states[w.Name],
			Apps: a.appDependencies(needed), Held: a.streamHeld(w)}
		f.Enabled, _ = a.Enabled(x)
		if why, err := a.StreamUntrusted(w); err == nil {
			f.Trusted, f.Untrusted = why == "", why
		}
		for _, h := range on {
			f.Hooks = append(f.Hooks, h.Name)
		}
		if w.Declared() {
			f.Events = StreamEvents(w, on)
		}
		f.Hint = StreamHint(w)
		out = append(out, f)
	}
	return out
}

type AppDependency struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Problem string `json:"problem,omitempty" desc:"Problem is what keeps it from being opened: not installed, not trusted."`
	Fix     string `json:"fix,omitempty" desc:"Fix is the command that fixes Problem, when there is one."`
}

func (a *App) appDependencies(names []string) []AppDependency {
	var out []AppDependency
	for _, name := range names {
		d, state, why := a.appState(name)
		v := AppDependency{Name: name, Running: state == appReady && a.appRunning(d)}
		if p := (ExternalApp{name}).Unmet(a, false); p != nil {
			v.Problem, v.Fix = appStateText(state, why), p.Fix
		}
		out = append(out, v)
	}
	return out
}

type ExternalAppView struct {
	NeededBy     []string
	HeldBy       []string
	Running      bool
	Trusted      bool
	Untrusted    string
	RunningError string
	ReopenFailed string
	ReopenFix    string
}

func (a *App) ExternalAppViews(ds []apps.ExternalApp) []ExternalAppView {
	needs, _, _ := a.appUsers()
	out := make([]ExternalAppView, len(ds))
	for i, d := range ds {
		v := ExternalAppView{NeededBy: []string{}, HeldBy: a.heldBy(d.Name)}
		if needs[d.Name] != nil {
			v.NeededBy = needs[d.Name]
		}
		if p := a.reopenFailure(d.Name); p != nil {
			v.ReopenFailed, v.ReopenFix = p.Text, p.Fix
		}
		if why, _, err := a.untrusted(ExternalAppInstallation(d), "changed since you trusted it: %s"); err == nil {
			v.Trusted, v.Untrusted = why == "", why
		}
		if v.Trusted {
			var err error
			if v.Running, err = a.running.Recent(d); err != nil {
				v.RunningError = err.Error()
			}
		}
		out[i] = v
	}
	return out
}
