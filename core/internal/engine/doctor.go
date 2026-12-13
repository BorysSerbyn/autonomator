package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (a *App) Diagnose(ctx context.Context, now time.Time, local bool) (out DoctorOutput) {
	out.Findings = []Finding{}
	defer func() { out.OK = out.Problems() == 0 }()
	add := func(area, subject, text, fix string) {
		out.Findings = append(out.Findings, Finding{Area: area, Subject: subject, Problem: runstatus.Problem{Text: text, Fix: fix}})
	}
	addProblem := func(area, subject string, p problem.Problem) { add(area, subject, p.Text(), p.Fix) }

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
			out.Findings = append(out.Findings, a.remoteFindings(ctx, status.Remotes, now)...)
		}
		for _, w := range status.Waiting {
			out.Findings = append(out.Findings, Finding{Area: "notifications", Subject: w.Title, Problem: runstatus.Problem{Text: "waits for me to acknowledge it",
				Fix: "acknowledge it from its notification or Notifications in the app, or `" + product.Command + " notifications ack " + w.ID + "`"},
				Warning: true})
		}
	}

	for _, p := range a.SecretsProblems() {
		addProblem("secrets", "secrets", p)
	}

	if r, err := a.Usage(ctx, now); err != nil {
		add("usage", "LLM usage limit", err.Error(), "")
	} else if r.Over {
		add("usage", "LLM usage limit", "scheduled runs don't start: "+r.Reason, r.Fix)
	}

	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		if p := a.reopenFailure(name); p != nil {
			addProblem("app", name, *p)
		}
	}

	if err := a.MigrationProblem(); err != nil {
		add("data", a.Layout.Data(), err.Error(), "fix what it says: the next command tries again")
	}
	for _, left := range a.Layout.LeftAsIs() {
		add("data", a.Layout.Data(), "left as it was when converting what an earlier version left: "+left, "fix what it says: the next command tries again")
	}

	all, broken, err := a.Runnables()
	if err != nil {
		add(vocabulary.ClockNoun, vocabulary.Tree+" folder", err.Error(), "")
		return out
	}
	for _, b := range broken {
		s := storeNamed(a.Layout, b.Name)
		add(s.noun, b.Path, b.Err.Error(), "fix the file, or `"+product.Command+" "+vocabulary.Tree+" delete "+b.Name+"` it")
	}
	for _, x := range all {
		area := x.store.noun
		rd := a.Assess(x)
		if !rd.broken && !rd.Config.Enabled {
			continue
		}
		rd.Check(ctx, a, x)
		name := x.Name()
		for _, p := range slices.Concat(rd.Problems, rd.self) {
			addProblem(area, name, p)
		}
		for _, w := range rd.Warnings {
			out.Findings = append(out.Findings, Finding{Area: area, Subject: name, Warning: true, Problem: runstatus.Problem{Text: w,
				Fix: "add " + prompts.Namespace + ".outcome to its prompt (`" + product.Command + " guide " + vocabulary.Tree + "`), then `" +
					product.Command + " " + vocabulary.Tree + " update " + name + " --from <file>`"}})
		}
		if !rd.broken {
			lastRunFinding(add, status, name)
		}
	}
	return out
}

func lastRunFinding(add func(area, subject, problem, fix string), status *runstatus.Status, name string) {
	if run := status.LastRun(name); run != nil && run.Outcome.Health() == runstatus.HealthError {
		if run.Outcome == runstatus.OutcomeNeedsReauth {
			add("run", name, "its last run needed a sign-in: "+run.Reason, product.Command+" auth status shows which one")
			return
		}
		add("run", name, "its last run "+string(run.Outcome)+": "+run.Reason, "see it: "+product.Command+" runs show "+run.ID)
	}
}
