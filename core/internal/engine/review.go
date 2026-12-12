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
	also      []string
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
	if t := approval.Trigger; t != nil {
		sv := a.StreamView(t.Stream)
		out.Stream = &sv
	}
	for _, p := range rd.untrusted {
		if y, err := a.findInstallation(p.About.Name()); err == nil {
			if ap, err := y.approval(a); err == nil {
				r.approvals[y.Name()] = ap
				r.also = append(r.also, y.Store().Noun()+" "+y.Name())
			}
		}
	}
	for i, app := range out.Apps {
		if _, too := r.approvals[app.Name]; too {
			if t, _, err := a.ExternalAppTrust(app.Name); err == nil {
				t.Off, t.By, t.TrustedToo = app.Off, app.By, true
				out.Apps[i] = t
			}
		}
	}
	if out.Stream != nil {
		_, out.Stream.TrustedToo = r.approvals[out.Stream.Name]
	}
	if approval.Surface != nil {
		out.Plugins = approval.Surface.Plugins
	}
	out.Changes, out.Trusted = rv.Changes, rv.Known && rv.Trusted
	if !out.Trusted {
		r.approvals[x.Name()] = approval
	}
	out.Trusted = out.Trusted && len(r.also) == 0
	t := a.TurnOn(x, rd)
	r.CanResume, r.TurnOn, r.done = t.Resumes, t.Ask, t.Done
	return r, nil
}

func (r *TrustReview) Also() []string { return r.also }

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
	for _, also := range r.also {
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
	if s := r.Out.Stream; s != nil && !s.Trusted {
		done = append(done, "It hears nothing: its stream "+s.Name+" "+s.Untrusted)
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
