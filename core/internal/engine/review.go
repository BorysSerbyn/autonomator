package engine

import (
	"context"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/former"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type TrustOutput struct {
	Routine     string                   `json:"routine"`
	Kind        string                   `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program; absent for an LLM routine (llm)."`
	Surface     trust.Surface            `json:"surface"`
	Program     *ProgramInfo             `json:"program,omitempty" desc:"Program is what trusting a program approves: the executable that\nruns (by checksum, with its description file), what it declares."`
	Tools       []llm.CheckedTool        `json:"tools,omitempty" desc:"Tools are its allowlisted tools with the server offering each and\nwhether it's read-only (absent when its servers couldn't be reached)."`
	ToolsError  string                   `json:"toolsError,omitempty" desc:"ToolsError says why its tools couldn't be checked (e.g. a server needs\na sign-in)."`
	Changes     []string                 `json:"changes" desc:"Changes since it was last trusted (empty for a first trust)."`
	Trusted     bool                     `json:"trusted" desc:"Trusted is whether it may run for real: it's trusted, and so is all it\ndepends on (Also is empty)."`
	Resumed     bool                     `json:"resumed,omitempty" desc:"Resumed is true when --resume turned its schedule on (it was paused),\nor turned a hook on."`
	Hook        bool                     `json:"hook,omitempty" desc:"Hook is true for a hook: Kind is its action's, and Trigger is what it\nacts on, which trusting it covers too."`
	Trigger     *trust.Trigger           `json:"trigger,omitempty"`
	On          *hooks.On                "json:\"on,omitempty\" desc:\"On is a hook's trigger as `hooks list` gives it: with its type's\\nlabel, as its stream declares it.\""
	Stream      *StreamTrust             `json:"stream,omitempty" desc:"Stream is the hook's stream: trusting the hook (--yes) trusts it\ntoo when it isn't trusted, so its review is part of the hook's."`
	Also        []string                 `json:"also,omitempty" desc:"Also are what trusting it trusts too, as it depends on them and they\naren't trusted: its stream, the apps it needs or turns off (\"stream keys\",\n\"app photos\")."`
	AlsoApps    []ExternalAppTrustOutput "json:\"alsoApps,omitempty\" desc:\"AlsoApps are the apps in Also, each as `apps trust --json` gives it:\\nthe process and the scripts (by checksum) that trusting it lets run.\""
	Warnings    []string                 `json:"warnings,omitempty" desc:"Warnings are what to weigh before trusting it: an LLM hook with\nwrite tools acts on outside event data."`
	SignIns     []SignInNeed             "json:\"signIns,omitempty\" desc:\"SignIns are the sign-ins it still needs before it works (`auth login\\n<name> --kind <kind>`): its servers', its own secrets' (a program's, a\\nhook's), and its stream's. Trusting doesn't wait for them.\""
	Holds       []AppDependencyView      `json:"holds,omitempty" desc:"Holds are the apps it holds closed while it runs: quit with their stop\nscripts first, and opened again after its run if they were running.\nTrusting it covers them."`
	Permissions []PermissionNeed         "json:\"permissions,omitempty\" desc:\"Permissions are what the OS must allow it before it works: an LLM\\nroutine's plugins', a program's own, a hook's action's and its\\nstream's, each with what declares it and what the scheduler last\\nfound (`permissions request <permission>` asks for one). Trusting\\ndoesn't wait for them; while one isn't granted it doesn't run.\""
}

type StreamTrust struct {
	Name        string            `json:"name"`
	Trusted     bool              `json:"trusted"`
	TrustedToo  bool              `json:"trustedToo,omitempty" desc:"TrustedToo is true when trusting the hook trusts it too (it's in the\nhook's Also)."`
	Untrusted   string            `json:"untrusted,omitempty" desc:"Untrusted says why not (no such stream, not trusted yet, changed)."`
	Description string            `json:"description,omitempty" desc:"Description, Mode and Program are what it is and runs (absent when\nthere's no such stream): its executable by checksum, its arguments\nand secrets, each stored or not."`
	Mode        former.StreamMode `json:"mode,omitempty" jsonschema:"enum=poll,enum=live"`
	Program     *ProgramInfo      `json:"program,omitempty"`
	Events      []StreamEvent     `json:"events,omitempty" desc:"Events are the events it declares it prints, which trusting it\ncovers (absent: it declares none, and may print any type)."`
	Changes     []string          `json:"changes,omitempty" desc:"Changes since it was last trusted (empty for a first trust)."`
}

type TrustReview struct {
	Out       TrustOutput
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
	r := &TrustReview{approvals: map[string]trust.Approval{}, Out: TrustOutput{Routine: x.Name(), Kind: x.Kind().Written(), Surface: trust.Surface{}.Normalized(),
		Changes: []string{}, Hook: x.IsHook(), Trigger: approval.Trigger, On: a.labeledOn(approval.Trigger),
		SignIns: a.SignInsNeeded(x), Permissions: a.Permissions(x), Holds: a.appDependencyViews(x.action.dependencies(a).apps(a, true))}}
	out := &r.Out
	if t := approval.Trigger; t != nil {
		out.Stream = a.hookStream(t.Stream)
	}
	for _, d := range x.Dependencies(a).walk(a, false) {
		p := d.Unmet(a, d.Off)
		if p == nil || p.Untrusted == "" {
			continue
		}
		if _, done := r.approvals[p.Untrusted]; done {
			continue
		}
		if y, err := a.findInstallation(p.Untrusted); err == nil {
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
		out.Surface = approval.Surface.Normalized()
	}
	if rv.Known {
		out.Changes = append(out.Changes, rv.Changes...)
		out.Trusted = rv.Trusted
	}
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
		out.Tools, toolsErr = llm.CheckTools(ctx, a.Connect(*p, rc.WorkFolder, ""), p.Servers, p.Tools)
		if toolsErr != nil {
			out.ToolsError = toolsErr.Error()
		}
		if w := x.WriteWarning(a.writesOf(*p, rc, out.Tools, toolsErr)); w != "" {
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

func (a *App) SignInCommands(needs []SignInNeed) string {
	var cmds []string
	for _, n := range needs {
		cmds = append(cmds, "`"+a.signInCommand(n)+"`")
	}
	return strings.Join(cmds, ", ")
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

func (a *App) hookStream(name string) *StreamTrust {
	wt := &StreamTrust{Name: name}
	w, err := a.FindStream(name)
	if err != nil {
		wt.Untrusted = err.Error()
		return wt
	}
	wt.Description, wt.Mode, wt.Program = w.Description, former.StreamMode(w.Mode), a.ProgramInfo(w.Program)
	if w.Declared() {
		wt.Events = StreamEvents(w, nil)
	}
	rv, err := a.Review(StreamInstallation(w))
	switch {
	case err != nil:
		wt.Untrusted = err.Error()
	case !rv.Known:
		wt.Untrusted = "not trusted yet"
	case !rv.Trusted:
		wt.Untrusted, wt.Changes = "changed since it was trusted", rv.Changes
	default:
		wt.Changes, wt.Trusted = rv.Changes, true
	}
	return wt
}
