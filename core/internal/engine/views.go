package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Offers []Offer

func (as Offers) Has(name string) bool {
	return slices.ContainsFunc(as, func(a Offer) bool { return a.Name == name })
}

func (as *Offers) add(name, of, subject string, flags ...string) *Offer {
	*as = append(*as, Offer{Name: name, Of: of, Subject: subject, Flags: flags})
	return &(*as)[len(*as)-1]
}

func (as *Offers) toggle(group, name string, turnOn, enabled, trusted bool, turnOnFlags ...string) {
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

type TurnOn struct {
	Resumes bool
	Resume  said.Text
	Resumed said.Text
	Unfit   []problem.Problem
}
