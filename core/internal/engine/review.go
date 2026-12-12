package engine

import (
	"context"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type TrustReview struct {
	Out       RoutineView
	TurnOn    string
	CanResume bool
	approvals map[string]trust.Approval
	done      string
}

func (a *App) ReviewTrust(x *Routine) (*TrustReview, error) {
	rd := a.Assess(x)
	if rd.ConfigErr != nil {
		return nil, rd.ConfigErr
	}
	rv, err := a.Review(x)
	if err != nil {
		return nil, err
	}
	approval, err := a.Approval(x)
	if err != nil {
		return nil, err
	}
	status, _ := a.RunStatus()
	r := &TrustReview{approvals: map[string]trust.Approval{}, Out: x.view(a, rd, status, time.Now())}
	out := &r.Out
	for _, p := range rd.untrusted {
		if y, err := a.findInstallation(p.About.Name()); err == nil {
			if ap, err := y.approval(a); err == nil {
				r.approvals[y.Name()] = ap
			}
		}
	}
	for i, row := range out.Dependencies {
		if row.TrustedToo && row.App != nil {
			if t, _, err := a.ExternalAppTrust(row.Name); err == nil {
				out.Dependencies[i].App = &t
			}
		}
	}
	if approval.Surface != nil {
		out.Plugins = approval.Surface.Plugins
	}
	out.Changes, out.Trusted = rv.Changes, rv.Known && rv.Trusted
	if !out.Trusted {
		r.approvals[x.Name()] = approval
	}
	out.Trusted = out.Trusted && len(r.Also()) == 0
	t := a.TurnOn(x, rd)
	r.CanResume, r.TurnOn, r.done = t.Resumes, t.Ask, t.Done
	return r, nil
}

func (r *TrustReview) Also() []string {
	var out []string
	for _, row := range r.Out.Dependencies {
		if row.TrustedToo {
			out = append(out, row.Called+" "+row.Name)
		}
	}
	return out
}

func (a *App) InspectTrust(ctx context.Context, x *Routine, r *TrustReview) {
	x.action.inspect(ctx, a, x, &r.Out)
}

func (a *App) ApplyTrust(x *Routine, r *TrustReview, resume bool) (string, error) {
	name := x.Name()
	if err := a.TrustWith(r.approvals); err != nil {
		return "", err
	}
	var done []string
	if _, self := r.approvals[name]; self {
		done = append(done, "Trusted "+name)
	}
	for _, also := range r.Also() {
		done = append(done, "Trusted its "+also)
	}
	if resume {
		if err := a.SetEnabled(x, true); err != nil {
			return "", err
		}
		done = append(done, r.done)
	}
	after, err := a.ReviewTrust(x)
	if err != nil {
		return "", err
	}
	was := r.Out
	r.Out = after.Out
	r.Out.Resumed, r.Out.CheckedTools, r.Out.ToolsError, r.Out.Warnings = resume, was.CheckedTools, was.ToolsError, was.Warnings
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
