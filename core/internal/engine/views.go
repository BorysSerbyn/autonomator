package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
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

func wontRun(rows []DependencyFacts) string {
	var labels []string
	for _, r := range rows {
		if r.Permission != nil && r.Permission.Blocks {
			labels = append(labels, r.Permission.Label)
		}
	}
	switch len(labels) {
	case 0:
		return ""
	case 1:
		return "It won't run until " + labels[0] + " is allowed."
	}
	return "It won't run until " + words.And(labels) + " are allowed."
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

type Finding struct {
	Area    string `json:"area"`
	Subject string `json:"subject"`
	runstatus.Problem
	Warning bool      `json:"warning,omitempty"`
	Kind    string    `json:"-"`
	Why     string    `json:"-"`
	WhySays said.Text `json:"-"`
	Name    string    `json:"-"`
	Section string    `json:"-"`
}

type DoctorFacts struct {
	OK       bool      `json:"ok"`
	Findings []Finding `json:"findings"`
}

func (o DoctorFacts) Problems() int {
	n := 0
	for _, f := range o.Findings {
		if !f.Warning {
			n++
		}
	}
	return n
}
