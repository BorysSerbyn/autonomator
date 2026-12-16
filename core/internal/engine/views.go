package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Actions []Action

func (as Actions) Has(name string) bool {
	return slices.ContainsFunc(as, func(a Action) bool { return a.Name == name })
}

func (as *Actions) add(name, of, subject string, flags ...string) *Action {
	*as = append(*as, Action{Name: name, Of: of, Subject: subject, Flags: flags})
	return &(*as)[len(*as)-1]
}

func (as *Actions) toggle(group, name string, turnOn, enabled, trusted bool, turnOnFlags ...string) {
	as.add("review", group, name)
	if turnOn {
		t := as.add("turn-on", group, name, turnOnFlags...)
		t.Review = !trusted
	}
	switch {
	case enabled:
		as.add("pause", group, name)
	case trusted:
		as.add("resume", group, name)
	}
}

func (st *SetupStepFacts) does(name, of, subject string, flags ...string) *Action {
	ac := st.Actions.add(name, of, subject, flags...)
	ac.Line = true
	return ac
}

type TurnOn struct {
	SetupStepFacts
	Resumes bool
	Resume  said.Text
	Resumed said.Text
}
