package engine

import (
	"context"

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

type reviewAsked struct{ Name string }

func (a *App) ReviewTrust(x Installation) (*TrustReview, error) {
	r, err := answered[TrustReview](a, &reviewAsked{x.Name()})
	return &r, err
}

func (q *reviewAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	x, err := a.findInstallation(q.Name)
	if err != nil {
		return nil, err
	}
	t, err := x.turnOn(a)
	if err != nil {
		return nil, err
	}
	records, err := a.trustRecords()
	if err != nil {
		return nil, err
	}
	rv, err := a.reviewIn(records, x)
	if err != nil {
		return nil, err
	}
	r := TrustReview{Trusted: rv.Trusted, Changes: rv.Changes, TurnOn: t, Approval: rv.Approval, Approvals: map[string]trust.Approval{}}
	if !rv.Trusted {
		r.Approvals[x.Name()] = rv.Approval
	}
	o, err := g.owner(q.Name)
	if err != nil {
		return nil, err
	}
	for _, p := range unmetIn(o.Below()) {
		if p.Fix.IsZero() {
			r.Unmet = append(r.Unmet, p.What)
		} else {
			r.Unmet = append(r.Unmet, said.T(p.What, " (fix: ", p.Fix, ")"))
		}
	}
	for _, p := range untrustedIn(needsBelow(o)) {
		y, err := a.findInstallation(p.On.Name())
		if _, seen := r.Approvals[p.On.Name()]; seen || err != nil {
			continue
		}
		if rv, err := a.reviewIn(records, y); err == nil {
			r.Approvals[y.Name()], r.Also = rv.Approval, append(r.Also, p.On.(Dependency).called()+" "+y.Name())
		}
	}
	r.Trusted = r.Trusted && len(r.Also) == 0
	return r, nil
}

func (x *Automation) ReviewView(a *App, r *TrustReview) (HookFacts, error) {
	vs, err := a.HookViews(x.Name())
	if err != nil || len(vs) == 0 {
		return HookFacts{}, err
	}
	v := vs[0]
	if r.Approval.Surface != nil {
		v.Plugins = r.Approval.Surface.Plugins
	}
	v.Changes = r.Changes
	return v, nil
}

func (a *App) InspectTrust(ctx context.Context, x *Automation, v *HookFacts) {
	x.action.inspect(ctx, a, x, v)
}

func (a *App) ApplyTrust(x Installation, r *TrustReview, resume bool) (said.Text, error) {
	name := x.Name()
	if err := a.TrustWith(r.Approvals); err != nil {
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
		if err := a.SetEnabled(x, true); err != nil {
			return said.Text{}, err
		}
		if err := a.Changed(); err != nil {
			return said.Text{}, err
		}
		done = append(done, r.TurnOn.Resumed)
	}
	after, err := a.ReviewTrust(x)
	if err != nil {
		return said.Text{}, err
	}
	for _, unmet := range after.Unmet {
		done = append(done, said.T("Before it runs, ", unmet))
	}
	return said.T(said.Join(". ", done...), "."), nil
}
