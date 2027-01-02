package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func (a *App) trustWith(approvals map[string]trust.Approval) error {
	if len(approvals) == 0 {
		return nil
	}
	return a.change(&trusted{Approvals: approvals, At: time.Now()})
}

type review struct {
	Approval trust.Approval
	Trusted  bool
	Changes  []string
	Why      said.Text
	Problem  *problem.Problem
}

func reviewOf(o needsTrust) review {
	if x := o.defined(); x != nil {
		return o.installed().reviewOf(x)
	}
	return review{Problem: o.fromFile().notLoading(false)}
}

func (in *Installed) reviewOf(x Installation) review { return reviewWith(x, in.trusted.Load()) }

func reviewWith(x Installation, rec *trust.Record) review {
	ap, err := x.approved()
	r := review{Approval: ap}
	switch {
	case err != nil:
		r.Problem = &problem.Problem{What: said.T("can't be checked: ", said.TextOf(err)), Severity: problem.Error}
		return r
	case rec == nil:
		r.Why = said.T("not trusted yet")
	default:
		r.Trusted = ap.Equal(rec.Approval)
		if !r.Trusted {
			r.Changes = ap.Changes(rec.Approval)
			r.Why = said.T("changed since you trusted it (" + strings.Join(r.Changes, "; ") + ")")
		}
	}
	if !r.Trusted {
		r.Problem = &problem.Problem{What: said.T("isn't trusted (", r.Why, ")"), Fix: TrustCommand(x), Severity: problem.Error, Setup: true,
			Step: problem.Step{Title: "Review " + x.Name(), Detail: "It doesn't run until you trust it."}}
		if rec != nil {
			r.Problem.Step.Detail = words.Capitalize(r.Why.String()) + "."
		}
	}
	return r
}

func (r review) untrusted() (said.Text, error) {
	switch {
	case !r.Why.IsZero():
		return said.T(r.Why, ": review it with `", r.Problem.Fix, "`"), nil
	case r.Problem != nil:
		return said.Text{}, &said.Error{Text: r.Problem.What}
	}
	return said.Text{}, nil
}

type untrustedAsked struct{ Store, Name string }

func (c *Client) Untrusted(s Store, name string) (said.Text, error) {
	return answered[said.Text](c, &untrustedAsked{s.Name(), name})
}

func (q *untrustedAsked) answer(_ context.Context, g *graph) (any, error) {
	o, _, err := g.installationIn(storeNamed(q.Store), q.Name)
	if err != nil {
		return nil, err
	}
	return reviewOf(o).untrusted()
}

func TrustCommand(x Installation) said.Text {
	return said.T(said.Cmd(x.Store().Name(), "trust", x.Name()))
}

type trusted struct {
	Approvals map[string]trust.Approval
	At        time.Time
}

func (c *trusted) asks(g *graph) (each askedChanges, err error) {
	for _, key := range slices.Sorted(maps.Keys(c.Approvals)) {
		o, _ := g.thingAt(key).(needsTrust)
		if o == nil {
			return nil, fmt.Errorf("%s isn't installed", calledByKey(key))
		}
		if err := g.mayBeTrusted(o); err != nil {
			return nil, err
		}
		each = append(each, askedOf(o, c.trusts)...)
	}
	return each, nil
}

func (g *graph) mayBeTrusted(o needsTrust) error {
	if !hasFile(o) {
		return fmt.Errorf("%s isn't installed", calledByKey(o.Key()))
	}
	return g.needsTakenIn(o)
}

func (c *trusted) trusts(w looper.Write, o needsTrust) error {
	if err := o.tendedBy().g.mayBeTrusted(o); err != nil {
		return err
	}
	o.installed().trusted.Store(w, &trust.Record{Approval: c.Approvals[o.Key()].Normalized(), TrustedAt: c.At})
	return nil
}

func trustedWith(ns []need) []needsTrust {
	var out []needsTrust
	for _, n := range ns {
		if o, ok := n.to.(needsTrust); ok && !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}

func reasonsWithUntrusted(found, untrusted []problem.Problem) []runstatus.Reason {
	for _, u := range untrusted {
		if !slices.ContainsFunc(found, func(p problem.Problem) bool { return p.On == u.On }) {
			found = append(found, u)
		}
	}
	return problem.Reasons(found)
}

func notTrusted(err error, x Installation) error {
	if errors.Is(err, programs.ErrChanged) {
		return said.Errorf("its executable isn't the one you trusted: review it with `%s`", TrustCommand(x))
	}
	return err
}
