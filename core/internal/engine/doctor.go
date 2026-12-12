package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Finding struct {
	Area       string `json:"area" jsonschema:"enum=scheduler,enum=remote,enum=secrets,enum=usage,enum=notifications,enum=routine,enum=hook,enum=app,enum=run,enum=data" desc:"Area is what it's about: scheduler, remote, secrets, usage, notifications, routine, hook, app (an external app), run or data (the data folder)."`
	Subject    string `json:"subject"`
	Problem    string `json:"problem"`
	Fix        string `json:"fix,omitempty"`
	Permission string "json:\"permission,omitempty\" desc:\"Permission is the permission it's about when one isn't granted\\n(`permissions request <permission>` asks the OS for it), and Open the\\naddress of the OS's page that turns it on (absent when there's none).\""
	Open       string `json:"open,omitempty"`
	Warning    bool   `json:"warning,omitempty" desc:"Warning is a finding that doesn't make the status red, nor doctor\nfail, but wants doing: an LLM routine without an outcome contract, or\na notification waiting for me to acknowledge it (health attention)."`
}

type DoctorOutput struct {
	OK       bool      `json:"ok" desc:"OK is that there are no findings but warnings."`
	Findings []Finding `json:"findings"`
}

func (o DoctorOutput) Problems() int {
	n := 0
	for _, f := range o.Findings {
		if !f.Warning {
			n++
		}
	}
	return n
}

func (a *App) Diagnose(ctx context.Context, now time.Time, local bool) (out DoctorOutput) {
	out.Findings = []Finding{}
	defer func() { out.OK = out.Problems() == 0 }()
	add := func(area, subject, problem, fix string) {
		out.Findings = append(out.Findings, Finding{Area: area, Subject: subject, Problem: problem, Fix: fix})
	}
	addProblem := func(area, subject string, p problem.Problem) {
		out.Findings = append(out.Findings, Finding{Area: area, Subject: subject, Problem: p.Text, Fix: p.Fix, Permission: p.Permission, Open: p.Open})
	}

	status, err := a.RunStatus()
	switch {
	case err != nil:
		add("scheduler", "run status", err.Error(), "")
	case !status.SchedulerAlive(now):
		add("scheduler", "scheduler", "isn't running, or stopped responding (run status isn't being refreshed)",
			"`"+product.Command+" login-items start` (opening "+product.Name+" runs it too); if it keeps stopping, `"+
				product.Command+" daemon` in a terminal shows why")
	case status.Problem != "":
		add("scheduler", "scheduler", status.Problem, "")
	}

	if status != nil {
		if !local {
			for _, r := range a.RemoteProblems(ctx, status.Remotes) {
				out.Findings = append(out.Findings, Finding{Area: r.Area, Subject: r.Subject, Problem: r.Text, Fix: r.Fix, Warning: r.Warning})
			}
		}
		for _, w := range status.Waiting {
			out.Findings = append(out.Findings, Finding{Area: "notifications", Subject: w.Title, Problem: "waits for me to acknowledge it",
				Fix:     "acknowledge it from its notification or Notifications in the app, or `" + product.Command + " notifications ack " + w.ID + "`",
				Warning: true})
		}
	}

	for _, left := range a.Layout.FormerPathsLeft() {
		out.Findings = append(out.Findings, Finding{Area: "data", Subject: left.Former,
			Problem: "is left from before streams: " + left.Kept + " was kept instead (it was there already, or saved more recently)",
			Fix:     "check that " + left.Kept + " is what you want, then delete " + left.Former, Warning: true})
	}

	for _, p := range a.SecretsProblems() {
		addProblem("secrets", "secrets", p)
	}

	if r, err := a.Usage(ctx, now); err != nil {
		add("usage", "LLM usage limit", err.Error(), "")
	} else if r.Over {
		fix := "wait for spend to fall out of the window, or raise the llm.budget.* budgets"
		if r.Kind == "plan" {
			fix = "wait for the plan's usage to reset, or raise llm.usage-limit"
		}
		add("usage", "LLM usage limit", "scheduled runs don't start: "+r.Reason, fix)
	}

	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		if p := a.reopenFailure(name); p != nil {
			addProblem("app", name, *p)
		}
	}

	all, broken, err := a.All()
	if err != nil {
		add("routine", "routines folder", err.Error(), "")
		return out
	}
	for _, b := range broken {
		add("routine", b.Path, b.Err.Error(), "fix the file, or `"+product.Command+" routines delete "+b.Name+"` it")
	}
	for _, x := range all {
		rd := a.Assess(x)
		if rd.ConfigErr == nil && !rd.Config.Enabled {
			continue
		}
		rd.Check(ctx, a, x)
		name := x.Name()
		for _, p := range rd.All() {
			addProblem("routine", name, p)
		}
		for _, w := range rd.Warnings {
			out.Findings = append(out.Findings, Finding{Area: "routine", Subject: name, Problem: w, Warning: true,
				Fix: "add " + routines.Namespace + ".outcome to its file (`" + product.Command + " guide routines`), then `" +
					product.Command + " routines update " + name + " --from <file>`"})
		}
		if rd.ConfigErr == nil {
			lastRunFinding(add, status, name, false)
		}
	}
	a.hookFindings(ctx, status, add, addProblem, func(f Finding) { out.Findings = append(out.Findings, f) })
	return out
}

func lastRunFinding(add func(area, subject, problem, fix string), status *runstatus.Status, name string, skipped bool) {
	run := status.LastRun(name)
	if run == nil {
		return
	}
	if run.Outcome == runstatus.OutcomeSkipped && !skipped {
		return
	}
	switch run.Outcome {
	case runstatus.OutcomeFailed, runstatus.OutcomeMissed, runstatus.OutcomeSkipped:
		add("run", name, fmt.Sprintf("its last run %s: %s", run.Outcome, run.Reason),
			"see it: "+product.Command+" runs show "+run.ID)
	case runstatus.OutcomeNeedsReauth:
		add("run", name, "its last run needed a sign-in: "+run.Reason, product.Command+" auth status shows which one")
	}
}

func (a *App) hookFindings(ctx context.Context, status *runstatus.Status, add func(area, subject, problem, fix string), addProblem func(area, subject string, p problem.Problem), warn func(Finding)) {
	all, broken, err := a.Hooks()
	if err != nil {
		add("hook", "hooks folder", err.Error(), "")
		return
	}
	for _, b := range broken {
		add("hook", b.Path, b.Err.Error(), "fix it, or `"+product.Command+" hooks delete "+b.Name+"` it")
	}
	for _, x := range all {
		rd := a.Assess(x)
		if rd.ConfigErr == nil && !rd.Config.Enabled {
			continue
		}
		rd.Check(ctx, a, x)
		for _, p := range rd.All() {
			addProblem("hook", x.Name(), p)
		}
		for _, w := range rd.Warnings {
			warn(Finding{Area: "hook", Subject: x.Name(), Problem: w, Warning: true,
				Fix: "add " + routines.Namespace + ".outcome to its prompt (`" + product.Command + " guide hooks`), then `" +
					product.Command + " hooks update " + x.Name() + " --from <file>`"})
		}
		if rd.ConfigErr == nil {
			lastRunFinding(add, status, x.Name(), true)
		}
	}
}
