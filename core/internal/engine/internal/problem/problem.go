package problem

import (
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Thing interface {
	Name() string
}

type Targeted interface {
	Target() runstatus.Target
}

func TargetOf(t Thing) runstatus.Target {
	if o, ok := t.(Targeted); ok {
		return o.Target()
	}
	return runstatus.Target{Action: "show-app"}
}

type Severity string

const (
	Error     Severity = "error"
	Attention Severity = "attention"
)

type Problem struct {
	On              Thing `json:"-"`
	What            said.Text
	Fix             said.Text
	Severity        Severity
	Setup           bool
	PassesPause     bool
	Blocks          bool
	JudgedAtTheTurn bool
	Quiet           bool
	Opens           runstatus.Target
	StoppedBy       string
	Failed          *runstatus.Run
}

func (p Problem) Target() runstatus.Target {
	if p.Opens != (runstatus.Target{}) {
		return p.Opens
	}
	return TargetOf(p.On)
}

func (p Problem) Reason() runstatus.Reason {
	return runstatus.Reason{Target: p.Target(), Text: p.What.String(), Fix: p.Fix.String(), Health: runstatus.Health(p.Severity), Setup: p.Setup, Quiet: p.Quiet, StoppedBy: p.StoppedBy, Failed: p.Failed}
}

func Reasons(ps []Problem) []runstatus.Reason {
	out := []runstatus.Reason{}
	for _, p := range ps {
		out = append(out, p.Reason())
	}
	return out
}

func (p Problem) StopsARun() bool { return p.Blocks || p.JudgedAtTheTurn }

func Blocking(ps []Problem) *Problem {
	return first(ps, func(p Problem) bool { return p.Blocks })
}

func StoppingARun(ps []Problem) *Problem { return first(ps, Problem.StopsARun) }

func first(ps []Problem, is func(Problem) bool) *Problem {
	for _, p := range ps {
		if is(p) {
			return &p
		}
	}
	return nil
}

func (p Problem) Err() error {
	switch {
	case p.Fix.IsZero():
		return &said.Error{Text: p.What}
	case p.Fix.IsCommand():
		return said.Errorf("%s: `%s`", p.What, p.Fix)
	}
	return said.Errorf("%s: %s", p.What, p.Fix)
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
