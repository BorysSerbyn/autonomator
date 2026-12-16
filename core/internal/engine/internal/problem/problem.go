package problem

import (
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Thing interface {
	Name() string
	Target() runstatus.Target
}

type Severity string

const (
	Error     Severity = "error"
	Attention Severity = "attention"
)

type Problem struct {
	On       Thing
	What     said.Text
	Fix      said.Text
	Severity Severity
	Setup    bool
}

func (p Problem) Err() error {
	if p.Fix.IsZero() {
		return &said.Error{Text: p.What}
	}
	return said.Errorf("%s: `%s`", p.What, p.Fix)
}

func Errors(ps []Problem) []Problem {
	var out []Problem
	for _, p := range ps {
		if p.Severity == Error {
			out = append(out, p)
		}
	}
	return out
}
