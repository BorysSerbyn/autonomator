package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type TrustReview struct {
	Trusted   bool
	Changes   []string
	Also      []string
	TurnOn    TurnOn
	Unmet     []said.Text
	Approval  trust.Approval
	Approvals map[string]trust.Approval
}

type reviewAsked struct{ Store, Name string }

func (a *App) ReviewTrust(s Store, name string) (*TrustReview, error) {
	if err := a.Changed(); err != nil {
		return nil, err
	}
	r, err := answered[TrustReview](a, &reviewAsked{s.Name(), name})
	return &r, err
}

func (q *reviewAsked) answer(_ context.Context, g *graph) (any, error) {
	o, x, err := g.installationIn(storeNamed(q.Store), q.Name)
	if err != nil {
		return nil, err
	}
	t, err := x.turnOn(g.app)
	if err != nil {
		return nil, err
	}
	rv := o.installed().review()
	if rv.Problem != nil && rv.Why.IsZero() {
		return nil, &said.Error{Text: rv.Problem.What}
	}
	r := TrustReview{Trusted: rv.Trusted, Changes: rv.Changes, TurnOn: t, Approval: rv.Approval, Approvals: map[string]trust.Approval{}}
	if !rv.Trusted {
		r.Approvals[x.Name()] = rv.Approval
	}
	for _, p := range statustree.Unmet(o.Below()) {
		if p.Fix.IsZero() {
			r.Unmet = append(r.Unmet, p.What)
		} else {
			r.Unmet = append(r.Unmet, said.T(p.What, " (fix: ", p.Fix, ")"))
		}
	}
	for _, n := range needsBelow(o) {
		y, ok := n.to.(UserDefined)
		if _, seen := r.Approvals[n.to.Name()]; seen || !ok {
			continue
		}
		if rv := y.installed().review(); !rv.Why.IsZero() {
			r.Approvals[n.to.Name()], r.Also = rv.Approval, append(r.Also, n.to.called()+" "+n.to.Name())
		}
	}
	r.Trusted = r.Trusted && len(r.Also) == 0
	return r, nil
}

func (a *App) ReviewView(name string, r *TrustReview) (HookFacts, error) {
	v, err := a.HookView(name)
	v.Changes = r.Changes
	return v, err
}

func (a *App) ApplyTrust(s Store, name string, r *TrustReview, resume bool) (said.Text, error) {
	if err := a.trustWith(r.Approvals); err != nil {
		return said.Text{}, err
	}
	var done []said.Text
	if _, self := r.Approvals[name]; self {
		done = append(done, said.T("Trusted "+name))
	}
	for _, also := range r.Also {
		done = append(done, said.T("Trusted its "+also))
	}
	if resume {
		if _, err := a.SetEnabled(s, name, true); err != nil {
			return said.Text{}, err
		}
		done = append(done, r.TurnOn.Resumed)
	}
	after, err := answered[TrustReview](a, &reviewAsked{s.Name(), name})
	if err != nil {
		return said.Text{}, err
	}
	for _, unmet := range after.Unmet {
		done = append(done, said.T("Before it runs, ", unmet))
	}
	return said.T(said.Join(". ", done...), "."), nil
}
