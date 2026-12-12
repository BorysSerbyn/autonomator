package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
)

type Readiness struct {
	Config    RunConfig
	ConfigErr error
	Untrusted string
	TrustErr  error
	Problems  []problem.Problem
	Tools     []llm.CheckedTool
	Warnings  []string

	trustCommand string
	all, action  []node
	untrusted    []problem.Problem
	blocked      bool
}

func (rd Readiness) trusted() bool {
	return rd.TrustErr == nil && rd.Untrusted == "" && len(rd.untrusted) == 0
}

func (rd Readiness) untrustedText() string {
	if rd.Untrusted != "" || len(rd.untrusted) == 0 {
		return rd.Untrusted
	}
	return rd.untrusted[0].Text()
}

func (rd Readiness) runs() bool {
	return rd.ConfigErr == nil && rd.trusted() && !rd.blocked
}

func (rd Readiness) onlyTrust() bool {
	if rd.ConfigErr != nil || rd.TrustErr != nil || rd.trusted() {
		return false
	}
	for _, p := range rd.Problems {
		if blocking(p) && !slices.ContainsFunc(rd.untrusted, func(u problem.Problem) bool { return u.About == p.About }) {
			return false
		}
	}
	return true
}

func (rd Readiness) All() []problem.Problem {
	if rd.ConfigErr != nil {
		return []problem.Problem{{What: rd.ConfigErr.Error()}}
	}
	all := slices.Clone(rd.Problems)
	switch {
	case rd.TrustErr != nil:
		all = append(all, problem.Problem{What: rd.TrustErr.Error()})
	case rd.Untrusted != "":
		all = append(all, problem.Problem{What: rd.Untrusted, Fix: rd.trustCommand})
	}
	return all
}

func (a *App) Assess(x *Routine) Readiness {
	rd := Readiness{trustCommand: TrustCommand(x)}
	rd.all, rd.action = x.walk(a)
	rd.untrusted = untrustedIn(a, rd.all)
	rd.Untrusted, rd.TrustErr = a.Untrusted(x)
	if rd.Config, rd.ConfigErr = a.RunConfig(x); rd.ConfigErr != nil {
		return rd
	}
	stopping, failing := x.problems(a, rd.action)
	for _, p := range unmetIn(a, rd.all) {
		if slices.ContainsFunc(rd.untrusted, func(u problem.Problem) bool { return u.About == p.About }) {
			p.Fix = rd.trustCommand + " (it trusts " + p.About.Name() + " too)"
		}
		stopping = append(stopping, p)
	}
	rd.blocked = slices.ContainsFunc(stopping, blocking)
	rd.Problems = slices.Concat(stopping, failing)
	if x.action.undeclaredOutcome() {
		rd.Warnings = append(rd.Warnings, prompts.ErrNoOutcome.Error()+
			"; until it does, it can report only done or failed, told nothing of what done means")
	}
	return rd
}

func (rd *Readiness) Check(ctx context.Context, a *App, x *Routine) {
	if rd.ConfigErr == nil {
		x.action.check(ctx, a, rd)
	}
}
