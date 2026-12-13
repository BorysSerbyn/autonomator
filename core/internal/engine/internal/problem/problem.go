package problem

import (
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Named interface{ Named() said.Text }

type Thing interface{ Name() string }

type Problem struct {
	What, Fix said.Text
	About     Thing
	By        []Named
	Outcome   runstatus.Outcome
}

func (p Problem) Text() said.Text {
	if len(p.By) == 0 {
		return p.What
	}
	return Spoken(p.By, p.What)
}

func Who(d Named) said.Text {
	if d == nil {
		return said.So("it")
	}
	return d.Named()
}

func Spoken(by []Named, predicate said.Text) said.Text {
	who := make([]said.Text, 0, len(by))
	for _, d := range by {
		if d == nil {
			who = []said.Text{Who(nil)}
			break
		}
		who = append(who, Who(d))
	}
	return said.Of("spoken", append([]said.Text{predicate}, who...)...)
}

func (p Problem) Err() error {
	if p.Fix.IsZero() {
		return &said.Error{Text: p.Text()}
	}
	return &said.Error{Text: said.Of("problem-fix", p.Text(), p.Fix)}
}
