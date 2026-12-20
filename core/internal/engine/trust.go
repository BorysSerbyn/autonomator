package engine

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

var forgetTrust = forgetter{left: "but not its trust", forget: func(g *graph, d deletion) error {
	return (&forgotten{Name: d.name}).apply(g)
}}

func (a *App) Trust(x Installation) error {
	ap, err := x.approval(a)
	if err != nil {
		return err
	}
	return a.TrustWith(map[string]trust.Approval{x.Name(): ap})
}

func (a *App) TrustWith(approvals map[string]trust.Approval) error {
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

func approvalOf(a *App, x Installation) *approved {
	ap, err := x.approval(a)
	return &approved{ap: ap, err: err, fix: TrustCommand(x)}
}

type approved struct {
	ap  trust.Approval
	err error
	fix said.Text
}

func (in *Installed) reviewOf(ap *approved) review {
	if ap == nil {
		return review{Problem: notLoaded()}
	}
	r := review{Approval: ap.ap}
	switch rec := in.trusted.Load(); {
	case ap.err != nil:
		r.Problem = &problem.Problem{What: said.T("can't be checked: " + ap.err.Error()), Severity: problem.Error}
		return r
	case rec == nil:
		r.Why = said.T("not trusted yet")
	default:
		r.Changes, r.Trusted = ap.ap.Changes(rec.Approval), ap.ap.Equal(rec.Approval)
		if !r.Trusted {
			r.Why = said.T("changed since you trusted it (" + strings.Join(r.Changes, "; ") + ")")
		}
	}
	if !r.Trusted {
		r.Problem = &problem.Problem{What: said.T("isn't trusted (", r.Why, ")"), Fix: ap.fix, Severity: problem.Error, Setup: true}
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

type untrustedAsked struct{ Name string }

func (a *App) Untrusted(x Installation) (said.Text, error) {
	return answered[said.Text](a, &untrustedAsked{x.Name()})
}

func (q *untrustedAsked) answer(_ context.Context, g *graph) (any, error) {
	o, x, err := g.installation(q.Name)
	if err != nil {
		return nil, err
	}
	return o.installed().reviewOf(approvalOf(g.app, x)).untrusted()
}

func TrustCommand(x Installation) said.Text {
	return said.T(said.Cmd(x.Store().Name(), "trust", x.Name()))
}

var whyNotEditable func(Layout) error

func LoadForEdit(path string, plugins []pluginapi.Plugin, secrets secrets.Store) (a *App, unlock func(), err error) {
	files := LayoutOf(path)
	if err := whyNotEditable(files); err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(files.Data(), 0o700); err != nil {
		return nil, nil, err
	}
	unlock, err = filelock.Lock(files.EditLock(), true)
	if err != nil {
		return nil, nil, err
	}
	if a, err = Load(path, plugins, secrets); err != nil {
		unlock()
		return nil, nil, err
	}
	return a, unlock, nil
}

type trusted struct {
	Approvals map[string]trust.Approval
	At        time.Time
}

func (c *trusted) apply(g *graph) error {
	owners := map[string]UserDefined{}
	for name := range c.Approvals {
		o, err := g.owner(name)
		if err != nil {
			return err
		}
		owners[name] = o
	}
	for name, ap := range c.Approvals {
		owners[name].installed().trusted.Store(&trust.Record{Approval: ap.Normalized(), TrustedAt: c.At})
	}
	return nil
}

type forgotten struct{ Name string }

func (c *forgotten) apply(g *graph) error {
	return errors.Join(g.inbox().forgotten(c.Name), g.forget(c.Name))
}

func untrustedIn(ns []need) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		o, ok := n.to.(UserDefined)
		if !ok || slices.ContainsFunc(out, func(p problem.Problem) bool { return p.On == n.to }) {
			continue
		}
		if o.installed().review().Why.IsZero() {
			continue
		}
		if p := blocking(n.to); p != nil {
			out = append(out, *p)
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

func (in *Installed) review() review {
	x, p := in.loaded()
	if p != nil {
		return review{Problem: notLoaded()}
	}
	return in.reviewOf(approvalOf(in.g.app, x))
}
