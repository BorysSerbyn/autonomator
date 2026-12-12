package engine

import (
	"context"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type TrustReview struct {
	Out       HookView
	TurnOn    string
	CanResume bool
	approvals map[string]trust.Approval
	done      string
}

func (a *App) ReviewTrust(x *Hook) (*TrustReview, error) {
	c, err := a.RunConfig(x)
	if err != nil {
		return nil, err
	}
	rv, err := a.Review(x)
	if err != nil {
		return nil, err
	}
	approval, err := a.Approval(x)
	if err != nil {
		return nil, err
	}
	all, action := x.walk(a)
	_, held := appsIn(action)
	status, _ := a.RunStatus()
	r := &TrustReview{approvals: map[string]trust.Approval{}, Out: x.View(a, status, time.Now())}
	out := &r.Out
	out.SignIns, out.Holds = a.unmetSignIns(all), appViews(a, held)
	if t := approval.Trigger; t != nil {
		sv := a.StreamView(t.Stream)
		out.Stream = &sv
	}
	for _, name := range untrustedIn(a, all) {
		if y, err := a.findInstallation(name); err == nil {
			if ap, err := y.approval(a); err == nil {
				r.approvals[y.Name()] = ap
				out.Also = append(out.Also, y.Store().Noun+" "+y.Name())
				if t, _, err := a.ExternalAppTrust(y.Name()); err == nil && y.Store() == externalAppStore {
					out.AlsoApps = append(out.AlsoApps, t)
				}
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
	out.Trusted = out.Trusted && len(out.Also) == 0
	t := a.TurnOn(x, c)
	r.CanResume, r.TurnOn, r.done = t.Resumes, t.Ask, t.Done
	return r, nil
}

func (a *App) InspectTrust(ctx context.Context, x *Hook, r *TrustReview) {
	out := &r.Out
	if p := x.Prompt(); p != nil {
		rc, _ := a.LLMConfig(*p)
		var toolsErr error
		out.CheckedTools, toolsErr = llm.CheckTools(ctx, a.Connect(*p, rc.WorkFolder, ""), p.Servers, p.Tools)
		if toolsErr != nil {
			out.ToolsError = toolsErr.Error()
		}
		if w := x.WriteWarning(a.writesOf(*p, rc, out.CheckedTools, toolsErr)); w != "" {
			out.Warnings = append(out.Warnings, w)
		}
	}
	if p := x.Program(); p != nil {
		out.Program = a.ProgramInfo(*p)
	}
}

func (a *App) ApplyTrust(x *Hook, r *TrustReview, resume bool) (string, error) {
	out, name := &r.Out, x.Name()
	if err := a.TrustWith(r.approvals); err != nil {
		return "", err
	}
	var done []string
	if _, self := r.approvals[name]; self {
		done = append(done, "Trusted "+name)
	}
	out.Trusted = true
	for _, also := range out.Also {
		done = append(done, "Trusted its "+also)
	}
	for i := range out.AlsoApps {
		out.AlsoApps[i].Trusted = true
	}
	if out.Stream != nil && r.approvals[out.Stream.Name].Stream != nil {
		out.Stream.Trusted, out.Stream.Untrusted = true, ""
	}
	if resume {
		if err := a.SetEnabled(x, true); err != nil {
			return "", err
		}
		out.Resumed = true
		done = append(done, r.done)
	}
	if out.Stream != nil && !out.Stream.Trusted {
		done = append(done, "It hears nothing: its stream "+out.Stream.Name+" "+out.Stream.Untrusted)
	}
	for _, p := range x.Dependencies(a).Unmet(a) {
		switch {
		case p.Untrusted != "":
		case p.Fix == "":
			done = append(done, "Before it runs, "+p.Text)
		default:
			done = append(done, "Before it runs, "+p.Text+" (fix: "+p.Fix+")")
		}
	}
	return strings.Join(done, ". ") + ".", nil
}

func (a *App) writesOf(r routines.Routine, rc LLMConfig, tools []llm.CheckedTool, toolsErr error) []string {
	var writes []string
	for _, t := range tools {
		if !t.ReadOnly {
			writes = append(writes, t.Name)
		}
	}
	if toolsErr != nil {
		writes = append(writes, r.Tools...)
	}
	return append(writes, a.WriteBuiltins(rc.BuiltinTools)...)
}
