package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

type Readiness struct {
	Config    RunConfig
	ConfigErr error
	Untrusted string
	TrustErr  error
	Problems  []problem.Problem
	Tools     []llm.CheckedTool
	Warnings  []string

	trustFix string
}

func (rd Readiness) All() []problem.Problem {
	if rd.ConfigErr != nil {
		return []problem.Problem{{Text: rd.ConfigErr.Error()}}
	}
	all := slices.Clone(rd.Problems)
	switch {
	case rd.TrustErr != nil:
		all = append(all, problem.Problem{Text: rd.TrustErr.Error()})
	case rd.Untrusted != "":
		all = append(all, problem.Problem{Text: rd.Untrusted, Fix: rd.trustFix, Trust: true})
	}
	return all
}

func (a *App) Assess(x *Hook) Readiness {
	rd := Readiness{trustFix: TrustCommand(x)}
	if rd.Config, rd.ConfigErr = a.RunConfig(x); rd.ConfigErr != nil {
		return rd
	}
	rd.Problems = append(x.problems(a), PermissionProblems(x.Name(), a.Permissions(x))...)
	rd.Untrusted, rd.TrustErr = a.Untrusted(x)
	if x.action.undeclaredOutcome() {
		rd.Warnings = append(rd.Warnings, routines.ErrNoOutcome.Error()+
			"; until it does, it can report only done or failed, told nothing of what done means")
	}
	return rd
}

func (rd *Readiness) Check(ctx context.Context, a *App, x *Hook) {
	if rd.ConfigErr == nil {
		x.action.check(ctx, a, rd)
	}
}
