package engine

import (
	"context"
	"strings"
	"time"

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
	f, err := a.trustStore().Load()
	if err != nil {
		return nil, err
	}
	rv, err := a.reviewIn(f, x)
	if err != nil {
		return nil, err
	}
	r := &TrustReview{Trusted: rv.Trusted, Changes: rv.Changes, TurnOn: t, approval: rv.Approval, approvals: map[string]trust.Approval{}}
	if !rv.Trusted {
		r.approvals[x.Name()] = rv.Approval
	}
	for _, n := range x.Dependencies(a).walk(a) {
		if _, seen := r.approvals[n.Name()]; seen || n.untrusted(a) == "" {
			continue
		}
		y, err := a.findInstallation(n.Name())
		if err != nil {
			continue
		}
		if rv, err := a.reviewIn(f, y); err == nil {
			r.approvals[y.Name()], r.Also = rv.Approval, append(r.Also, n.called()+" "+n.Name())
		}
	}
	r.Trusted = r.Trusted && len(r.Also) == 0
	return r, nil
}

func (x *Routine) ReviewView(a *App, r *TrustReview) RoutineView {
	status, _ := a.RunStatus()
	v := x.View(a, status, time.Now())
	if r.approval.Surface != nil {
		v.Plugins = r.approval.Surface.Plugins
	}
	v.Changes = r.Changes
	return v
}

func (a *App) InspectTrust(ctx context.Context, x *Routine, v *RoutineView) {
	x.action.inspect(ctx, a, x, v)
}

func (a *App) ApplyTrust(x Installation, r *TrustReview, resume bool) (string, error) {
	name := x.Name()
	if err := a.TrustWith(r.approvals); err != nil {
		return "", err
	}
	var done []string
	if _, self := r.approvals[name]; self {
		done = append(done, "Trusted "+name)
	}
	for _, also := range r.Also {
		done = append(done, "Trusted its "+also)
	}
	if resume {
		if err := a.SetEnabled(x, true); err != nil {
			return "", err
		}
		done = append(done, r.TurnOn.Resumed)
	}
	for _, p := range x.Dependencies(a).Unmet(a) {
		switch p.Fix {
		case "":
			done = append(done, "Before it runs, "+p.Text())
		default:
			done = append(done, "Before it runs, "+p.Text()+" (fix: "+p.Fix+")")
		}
	}
	return strings.Join(done, ". ") + ".", nil
}
