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
	approval  trust.Approval
	approvals map[string]trust.Approval
}

func (a *App) ReviewTrust(x Installation) (*TrustReview, error) {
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
	r := &TrustReview{Trusted: rv.Trusted, Changes: rv.Changes, TurnOn: t, approval: rv.Approval, approvals: map[string]trust.Approval{}}
	if !rv.Trusted {
		r.approvals[x.Name()] = rv.Approval
	}
	for _, n := range x.Dependencies(a).walk(a) {
		if _, seen := r.approvals[n.Name()]; seen || n.untrusted(a).IsZero() {
			continue
		}
		y, err := a.findInstallation(n.Name())
		if err != nil {
			continue
		}
		if rv, err := a.reviewIn(records, y); err == nil {
			r.approvals[y.Name()], r.Also = rv.Approval, append(r.Also, n.called()+" "+n.Name())
		}
	}
	r.Trusted = r.Trusted && len(r.Also) == 0
	return r, nil
}

func (x *Hook) ReviewView(a *App, r *TrustReview) (HookFacts, error) {
	vs, err := a.HookViews(x.Name())
	if err != nil || len(vs) == 0 {
		return HookFacts{}, err
	}
	v := vs[0]
	if r.approval.Surface != nil {
		v.Plugins = r.approval.Surface.Plugins
	}
	v.Changes = r.Changes
	return v, nil
}

func (a *App) InspectTrust(ctx context.Context, x *Hook, v *HookFacts) {
	x.action.inspect(ctx, a, x, v)
}

func (a *App) ApplyTrust(x Installation, r *TrustReview, resume bool) (said.Text, error) {
	name := x.Name()
	if err := a.TrustWith(r.approvals); err != nil {
		return said.Text{}, err
	}
	var done []said.Text
	if _, self := r.approvals[name]; self {
		done = append(done, said.T("Trusted "+name))
	}
	for _, also := range r.Also {
		done = append(done, said.T("Trusted its "+also))
	}
	if resume {
		if err := a.SetEnabled(x, true); err != nil {
			return said.Text{}, err
		}
		done = append(done, r.TurnOn.Resumed)
	}
	for _, p := range x.Dependencies(a).Unmet(a) {
		if p.Fix.IsZero() {
			done = append(done, said.T("Before it runs, ", p.What))
		} else {
			done = append(done, said.T("Before it runs, ", p.What, " (fix: ", p.Fix, ")"))
		}
	}
	return said.T(said.Join(". ", done...), "."), nil
}
