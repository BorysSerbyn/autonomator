package engine

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

var forgetTrust = forgetter{left: "but not its trust", forget: func(a *App, d deletion) error {
	defer a.Reread()
	return a.change(&forgotten{Name: d.name})
}}

func (a *App) Approval(x Installation) (trust.Approval, error) { return x.approval(a) }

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
	defer a.Reread()
	return a.change(&trusted{Approvals: approvals, At: time.Now()})
}

type Review struct {
	Known, Trusted bool
	Changes        []string
	Approval       trust.Approval
}

func approvalOf(a *App, x Installation) *approved {
	ap, err := x.approval(a)
	return &approved{ap: ap, err: err, fix: TrustCommand(x)}
}

func (s *installationState) approve(a *App, x Installation) { s.approved.Store(approvalOf(a, x)) }

func (s *installationState) review() (Review, error) { return s.reviewOf(s.approved.Load()) }

func (s *installationState) reviewOf(ap *approved) (Review, error) {
	var r Review
	if ap == nil {
		return r, nil
	}
	r.Approval = ap.ap
	rec := s.trusted.Load()
	r.Known = rec != nil
	if ap.err != nil || rec == nil {
		return r, ap.err
	}
	r.Changes, r.Trusted = ap.ap.Changes(rec.Approval), ap.ap.Equal(rec.Approval)
	return r, nil
}

func (s *installationState) trustState() (why said.Text, p *problem.Problem) {
	return s.trustOf(s.approved.Load())
}

func (s *installationState) trustOf(ap *approved) (why said.Text, p *problem.Problem) {
	if ap == nil {
		return said.Text{}, nil
	}
	r, err := s.reviewOf(ap)
	switch why = r.why(); {
	case !r.Known:
	case err != nil:
		return said.Text{}, &problem.Problem{What: said.T("can't be checked: " + err.Error()), Severity: problem.Error}
	case why.IsZero():
		return said.Text{}, nil
	}
	return why, &problem.Problem{What: said.T("isn't trusted (", why, ")"), Fix: ap.fix, Severity: problem.Error, Setup: true}
}

func (s *installationState) trustedItself() bool {
	why, p := s.trustState()
	return why.IsZero() && p == nil
}

func (s *installationState) untrusted(ap *approved) (said.Text, error) {
	switch why, p := s.trustOf(ap); {
	case !why.IsZero():
		return said.T(why, ": review it with `", ap.fix, "`"), nil
	case p != nil:
		return said.Text{}, &said.Error{Text: p.What}
	}
	return said.Text{}, nil
}

type untrustedAsked struct{ Name string }

func (a *App) Untrusted(x Installation) (said.Text, error) {
	return answered[said.Text](a, &untrustedAsked{x.Name()})
}

func (q *untrustedAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	x, err := a.findInstallation(q.Name)
	if err != nil {
		return nil, err
	}
	o, err := g.owner(q.Name)
	if err != nil {
		return nil, err
	}
	return o.own().untrusted(approvalOf(a, x))
}

func (r Review) why() said.Text {
	switch {
	case !r.Known:
		return said.T("not trusted yet")
	case !r.Trusted:
		return said.T("changed since you trusted it (" + strings.Join(r.Changes, "; ") + ")")
	}
	return said.Text{}
}

func TrustCommand(x Installation) said.Text {
	return said.T(said.Cmd(x.Store().Name(), "trust", x.Name()))
}

func LoadForEdit(path string, plugins []pluginapi.Plugin, secrets secrets.Store) (a *App, unlock func(), err error) {
	files := LayoutOf(path)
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

func (c *trusted) Apply(g *graph) error {
	for name, ap := range c.Approvals {
		o, err := g.owner(name)
		if err != nil {
			return err
		}
		o.own().trusted.Store(&trust.Record{Approval: ap.Normalized(), TrustedAt: c.At})
	}
	return nil
}

type forgotten struct{ Name string }

func (c *forgotten) Apply(g *graph) error {
	g.forget(c.Name)
	return nil
}

func untrustedIn(ns []need) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		o, ok := n.to.(owner)
		if !ok || slices.ContainsFunc(out, func(p problem.Problem) bool { return p.On == n.to }) {
			continue
		}
		if why, _ := o.own().trustState(); why.IsZero() {
			continue
		}
		if p := blocking(n.to); p != nil {
			out = append(out, *p)
		}
	}
	return out
}
