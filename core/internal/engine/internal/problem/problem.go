package problem

import (
	"strings"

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
		return said.T("it")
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
	if len(who) > 1 && len(predicate.Parts) > 0 && strings.HasPrefix(predicate.Parts[0].Text, "needs ") {
		predicate.Parts = append([]said.Part{{Text: "need " + strings.TrimPrefix(predicate.Parts[0].Text, "needs ")}}, predicate.Parts[1:]...)
	}
	return said.T(said.Join(" and ", who...), " ", predicate)
}

func (p Problem) Err() error {
	if p.Fix.IsZero() {
		return &said.Error{Text: p.Text()}
	}
	return said.Errorf("%s: `%s`", p.Text(), p.Fix)
}
