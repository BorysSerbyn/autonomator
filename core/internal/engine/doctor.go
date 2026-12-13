package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (a *App) Diagnose(ctx context.Context, now time.Time, local bool) (out DoctorFacts) {
	out.Findings = []Finding{}
	defer func() { out.OK = out.Problems() == 0 }()
	add := func(area, subject, text, fix string) {
		out.Findings = append(out.Findings, Finding{Area: area, Subject: subject, Problem: runstatus.Problem{Text: text, Fix: fix}})
	}
	addProblem := func(area, subject string, p problem.Problem) {
		out.Findings = append(out.Findings, Finding{Area: area, Subject: subject, Problem: runstatus.Problem{Says: p.Text(), FixSays: p.Fix}})
	}
	kind := func(f Finding) { out.Findings = append(out.Findings, f) }

	status, err := a.RunStatus()
	switch {
	case err != nil:
		add("scheduler", "run status", err.Error(), "")
	case !status.SchedulerAlive(now):
		kind(Finding{Area: "scheduler", Subject: "scheduler", Kind: "scheduler"})
	case status.Problem != "" || !status.ProblemSays.IsZero():
		out.Findings = append(out.Findings, Finding{Area: "scheduler", Subject: "scheduler", Problem: runstatus.Problem{Text: status.Problem, Says: status.ProblemSays}})
	}

	if status != nil {
		if !local {
			out.Findings = append(out.Findings, a.remoteFindings(ctx, status.Remotes)...)
		}
		for _, w := range status.Waiting {
			kind(Finding{Area: "notifications", Subject: w.Title, Kind: "waiting", Name: w.ID, Warning: true})
		}
	}

	for _, p := range a.SecretsProblems() {
		addProblem("secrets", "secrets", p)
	}

	if r, err := a.Usage(ctx, now); err != nil {
		add("usage", "LLM usage limit", err.Error(), "")
	} else if r.Over {
		kind(Finding{Area: "usage", Subject: "LLM usage limit", Kind: "usage", Why: r.Reason, Problem: runstatus.Problem{Fix: r.Fix}})
	}

	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		if p := a.reopenFailure(name); p != nil {
			addProblem("app", name, *p)
		}
	}

	if err := a.MigrationProblem(); err != nil {
		kind(Finding{Area: "data", Subject: a.Layout.Data(), Kind: "migration", Why: err.Error()})
	}
	for _, left := range a.Layout.LeftAsIs() {
		kind(Finding{Area: "data", Subject: a.Layout.Data(), Kind: "left", Why: left})
	}

	all, broken, err := a.Runnables()
	if err != nil {
		kind(Finding{Kind: "folder", Why: err.Error()})
		return out
	}
	for _, b := range broken {
		kind(Finding{Subject: b.Path, Kind: "broken", WhySays: said.TextOf(b.Err), Name: b.Name, Section: b.stored.Section})
	}
	for _, x := range all {
		section := x.Section()
		rd := a.Assess(x)
		if !rd.broken && !rd.Config.Enabled {
			continue
		}
		rd.Check(ctx, a, x)
		name := x.Name()
		for _, p := range slices.Concat(rd.Problems, rd.self) {
			kind(Finding{Subject: name, Section: section, Problem: runstatus.Problem{Says: p.Text(), FixSays: p.Fix}})
		}
		for _, w := range rd.Warnings {
			kind(Finding{Subject: name, Section: section, Kind: "outcome", Why: w, Name: name, Warning: true})
		}
		if !rd.broken {
			lastRunFinding(kind, status, name)
		}
	}
	return out
}

func lastRunFinding(kind func(Finding), status *runstatus.Status, name string) {
	if run := status.LastRun(name); run != nil && run.Outcome.Health() == runstatus.HealthError {
		f := Finding{Area: "run", Subject: name, Kind: "failed", Why: string(run.Outcome) + ": " + run.Reason, Name: run.ID}
		if run.Outcome == runstatus.OutcomeNeedsReauth {
			f.Kind, f.Why = "reauth", run.Reason
		}
		kind(f)
	}
}
