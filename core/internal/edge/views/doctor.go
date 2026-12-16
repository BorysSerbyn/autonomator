package views

import "github.com/BorysSerbyn/autonomator/core/internal/runstatus"

type DoctorOutput struct {
	OK       bool               `json:"ok" desc:"OK is that no problem is an error: attention ones don't fail doctor."`
	Problems []runstatus.Reason `json:"problems" desc:"Problems are run status's reasons: every problem in the tree, each once, with its fix as its detail."`
}

func (o DoctorOutput) Errors() int {
	n := 0
	for _, p := range o.Problems {
		if p.Health == runstatus.HealthError {
			n++
		}
	}
	return n
}

func Doctor(s *runstatus.Status) DoctorOutput {
	out := DoctorOutput{Problems: s.Reasons}
	if out.Problems == nil {
		out.Problems = []runstatus.Reason{}
	}
	out.OK = out.Errors() == 0
	return out
}
