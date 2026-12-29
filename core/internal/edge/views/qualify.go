package views

import "github.com/BorysSerbyn/autonomator/core/internal/runstatus"

type Origin interface {
	Of(name *string)
	Standing(r *runstatus.Entry)
	Actions(name string, actions Actions) Actions
	From() (string, runstatus.RemoteState)
}

func (v *HookView) Qualify(o Origin) {
	local := v.Name
	o.Standing(&v.Entry)
	o.Of(&v.Name)
	if v.On != nil {
		o.Of(&v.On.Stream)
	}
	if v.LastRun != nil {
		o.Of(&v.LastRun.ID)
	}
	for i := range v.GapList {
		o.Of(&v.GapList[i].Run)
	}
	v.Path, v.Folder, v.PingURL = "", "", ""
	v.Remote, v.RemoteState = o.From()
	v.Target = v.Target.OnRemote(v.Remote)
	qualifyProblems(o, &v.Problems)
	v.Actions = o.Actions(local, v.Actions)
	for i := range v.Dependencies {
		v.Dependencies[i].Qualify(o)
	}
}

func (v *StreamView) Qualify(o Origin) {
	local := v.Name
	o.Of(&v.Name)
	v.Path = ""
	for i := range v.Dependents {
		o.Of(&v.Dependents[i].Name)
	}
	for i := range v.Events {
		for j := range v.Events[i].Hooks {
			o.Of(&v.Events[i].Hooks[j])
		}
	}
	v.Remote, v.RemoteState = o.From()
	qualifyProblems(o, &v.Problems)
	v.Actions = o.Actions(local, v.Actions)
	for i := range v.Dependencies {
		v.Dependencies[i].Qualify(o)
	}
}

func (r *DependencyRow) Qualify(o Origin) {
	switch {
	case r.Stream != nil:
		r.Stream.Qualify(o)
	case r.App != nil:
		qualifyProblems(o, &r.App.Problems)
	case r.Permission != nil:
		qualifyProblems(o, &r.Permission.Problems)
	case r.SignIn != nil:
		qualifyProblems(o, &r.SignIn.Problems)
	case r.Plugin != nil:
		qualifyProblems(o, &r.Plugin.Problems)
	case r.Automation != nil:
		r.Automation.Qualify(o)
	case r.Dataset != nil:
		qualifyProblems(o, &r.Dataset.Problems)
	}
}

func qualifyProblems(o Origin, ps *[]runstatus.Reason) {
	remote, _ := o.From()
	*ps = runstatus.OnRemoteAll(remote, *ps)
}
