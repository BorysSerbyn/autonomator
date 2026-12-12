package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Origin interface {
	Of(name *string)
	Standing(name string, health *runstatus.Health, summary *string, running *bool)
	Actions(name string, actions Actions) Actions
	From() (string, runstatus.RemoteState)
}

func (v *RoutineView) Qualify(o Origin) {
	local := v.Name
	o.Standing(v.Name, &v.Health, &v.Summary, &v.Running)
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
	v.Path, v.Folder = "", ""
	v.Remote, v.RemoteState = o.From()
	v.Actions = o.Actions(local, v.Actions)
	for i := range v.Dependencies {
		if s := v.Dependencies[i].Stream; s != nil {
			s.Qualify(o)
		}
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
		for j := range v.Events[i].Routines {
			o.Of(&v.Events[i].Routines[j])
		}
	}
	v.Remote, v.RemoteState = o.From()
	v.Actions = o.Actions(local, v.Actions)
}

func (v *LogsOutput) Qualify(o Origin) {
	o.Of(&v.Name)
	for i := range v.Runs {
		o.Of(&v.Runs[i])
	}
}

func (v *ClickOutput) Qualify(o Origin) {
	for _, s := range []*string{&v.Notification, &v.Routine, &v.Run, &v.Stream} {
		o.Of(s)
	}
}
