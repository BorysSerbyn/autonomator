package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
)

type Readiness struct {
	Config   RunConfig
	Problems []problem.Problem
	Tools    []mcp.Tool
	Warnings []string

	broken       bool
	trustCommand said.Text
	all, action  []node
	untrusted    []problem.Problem
	self         []problem.Problem
	blocked      bool
}

func (rd Readiness) trusted() bool { return len(rd.untrusted) == 0 }

func (rd Readiness) untrustedText() said.Text {
	if rd.trusted() {
		return said.Text{}
	}
	return rd.untrusted[0].Text()
}

func (rd Readiness) runs() bool { return !rd.broken && rd.trusted() && !rd.blocked }

func (rd Readiness) onlyTrust() bool {
	if rd.broken || rd.trusted() {
		return false
	}
	for _, p := range rd.Problems {
		if blocking(p) && !slices.ContainsFunc(rd.untrusted, func(u problem.Problem) bool { return u.About == p.About }) {
			return false
		}
	}
	return true
}

func (rd Readiness) Err() error {
	if len(rd.Problems) == 0 {
		return nil
	}
	return rd.Problems[0].Err()
}

func (a *App) Assess(x *Hook) Readiness {
	rd := Readiness{trustCommand: TrustCommand(x)}
	rd.all, rd.action = x.walk(a)
	rd.untrusted = untrustedIn(a, rd.all)
	var self []problem.Problem
	switch why, err := a.Untrusted(x); {
	case err != nil:
		self = []problem.Problem{{What: said.TextOf(err), About: x}}
	case !why.IsZero():
		self = []problem.Problem{{What: why, Fix: rd.trustCommand, About: x}}
	}
	rd.self, rd.untrusted = self, append(self, rd.untrusted...)
	var err error
	if rd.Config, err = a.RunConfig(x); err != nil {
		rd.broken, rd.self, rd.Problems = true, nil, []problem.Problem{{What: said.TextOf(err), About: x}}
		return rd
	}
	stopping, failing := x.problems(a, rd.action)
	for _, p := range unmetIn(a, rd.all) {
		if slices.ContainsFunc(rd.untrusted, func(u problem.Problem) bool { return u.About == p.About }) {
			p.Fix = said.T(rd.trustCommand, " (it trusts "+p.About.Name()+" too)")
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

func (rd *Readiness) Check(ctx context.Context, a *App, x *Hook) {
	if !rd.broken {
		x.action.check(ctx, a, rd)
	}
}
