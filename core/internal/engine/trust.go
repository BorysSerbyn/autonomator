package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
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

func reviewOf(o UserDefined) review {
	if x := o.defined(); x != nil {
		return o.installed().reviewOf(x)
	}
	return review{Problem: o.fromFile().notLoading(false)}
}

func (in *Installed) reviewOf(x Installation) review {
	ap, err := x.approved()
	r := review{Approval: ap}
	switch rec := in.trusted.Load(); {
	case err != nil:
		r.Problem = &problem.Problem{What: said.T("can't be checked: " + err.Error()), Severity: problem.Error}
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
		r.Problem = &problem.Problem{What: said.T("isn't trusted (", r.Why, ")"), Fix: TrustCommand(x), Severity: problem.Error, Setup: true}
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

func (c *trusted) apply(g *graph) (effect, error) {
	owners := map[string]UserDefined{}
	for key := range c.Approvals {
		o, _ := g.exists.At(key).(UserDefined)
		if o == nil || !hasFile(o) {
			return effect{}, fmt.Errorf("%s isn't installed", strings.Replace(key, ":", " ", 1))
		}
		if err := g.unready(o); err != nil {
			return effect{}, err
		}
		owners[key] = o
	}
	did := changed()
	for key, ap := range c.Approvals {
		owners[key].installed().trusted.Store(&trust.Record{Approval: ap.Normalized(), TrustedAt: c.At})
		did.nodes = append(did.nodes, owners[key])
	}
	return did, nil
}

func untrustedIn(ns []need) []problem.Problem {
	var out []problem.Problem
	for _, o := range trustedWith(ns) {
		if reviewOf(o).Why.IsZero() {
			continue
		}
		if p := blocking(o); p != nil {
			out = append(out, *p)
		}
	}
	return out
}

func trustedWith(ns []need) []UserDefined {
	var out []UserDefined
	add := func(o UserDefined) {
		if !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	for _, n := range ns {
		if o, ok := n.to.(UserDefined); ok {
			add(o)
		}
		if p, ok := n.to.(*Plugin); ok {
			if of := p.accountOf(); of != nil {
				add(of)
			}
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
