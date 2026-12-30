package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func (in *installedWith[D, P]) readsItsFile(g *graph, of thing) *evaluating.Output[fileSays[D]] {
	in.file = g.evaluator(of, WhatItsFileSays, evaluating.Of4(&in.definition, &in.unloaded, &in.trusted, &in.taken, in.whatItsFileSays))
	return in.file
}

func (in *installedWith[D, P]) whatItsFileSays(def *D, why *unloaded, trusted *trust.Record, taken *fileTaken) fileSays[D] {
	is := fileSays[D]{def: def, unread: taken == nil, unusable: in.notLoadingAs(why, def != nil), neverInstalled: def == nil && why == nil}
	if is.unusable == nil {
		r := reviewWith(P(def), trusted)
		is.unusable, is.untrusted, is.changes = r.Problem, !r.Why.IsZero(), r.Changes
	}
	return is
}

func (in *installedWith[D, P]) isUntrusted(look *evaluating.Look) bool {
	return evaluating.NowIn(look, in.file).untrusted
}

func (f fileSays[D]) judgedOf(d Dependency) statustree.Verdict {
	v := statustree.Verdict{NotTakenIn: f.unread, Untrusted: f.untrusted}
	if f.unusable != nil && !f.unread {
		v.Problems = []problem.Problem{blocks(d, *f.unusable)}
	}
	return v
}
