package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Actions []Action

func (as Actions) Has(name string) bool {
	return slices.ContainsFunc(as, func(a Action) bool { return a.Name == name })
}

func (as *Actions) add(name string, command ...string) *Action {
	*as = append(*as, Action{Name: name, Command: command})
	return &(*as)[len(*as)-1]
}

func (as *Actions) toggle(group, name string, turnOn, enabled, trusted bool, turnOnFlags ...string) {
	as.add("review", group, "trust", name, "--check")
	if turnOn {
		t := as.add("turn-on", append([]string{group, "trust", name, "--yes"}, turnOnFlags...)...)
		t.Review = !trusted
	}
	switch {
	case enabled:
		as.add("pause", group, "pause", name)
	case trusted:
		as.add("resume", group, "resume", name)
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

func (st *SetupStepFacts) does(name string, args ...string) *Action {
	ac := st.Actions.add(name, args...)
	ac.Line = true
	return ac
}

type TurnOn struct {
	SetupStepFacts
	Resumes bool
	Resume  string
	Resumed string
}

type Finding struct {
	Area    string `json:"area"`
	Subject string `json:"subject"`
	runstatus.Problem
	Warning bool   `json:"warning,omitempty"`
	Kind    string `json:"-"`
	Why     string `json:"-"`
	Name    string `json:"-"`
	Section string `json:"-"`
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
