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
	On       Thing `json:"-"`
	What     said.Text
	Fix      said.Text
	Severity Severity
	Setup    bool
	Blocks   bool
	Opens    runstatus.Target
}

func (p Problem) Target() runstatus.Target {
	if p.Opens != (runstatus.Target{}) {
		return p.Opens
	}
	return p.On.Target()
}

func Blocking(ps []Problem) *Problem {
	for _, p := range ps {
		if p.Blocks {
			return &p
		}
	}
	return nil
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

func Worst(ps []Problem) *Problem {
	if errs := Errors(ps); len(errs) > 0 {
		return &errs[0]
	}
	if len(ps) > 0 {
		return &ps[0]
	}
	return nil
}

func Health(ps []Problem) runstatus.Health {
	if p := Worst(ps); p != nil {
		return runstatus.Health(p.Severity)
	}
	return runstatus.HealthOK
}
