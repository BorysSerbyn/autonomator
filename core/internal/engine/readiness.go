package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

// Readiness is whether a routine of either kind can run, as far as can be
// told without running it. It's the one set of checks behind doctor, routines
// check, setup, the scheduler and routines list; each reports what it needs.
type Readiness struct {
	// Config is the routine's effective settings. ConfigErr says why they
	// don't resolve; then nothing else is checked.
	Config    RunConfig
	ConfigErr error
	// Untrusted says why it may not run for real, and how to fix that (""
	// when it may). TrustErr is a failure to read what was trusted.
	Untrusted string
	TrustErr  error
	// Problems keep it from running whether trusted or not: an LLM routine's
	// missing folder, built-in tools its backend doesn't have, a model whose
	// provider isn't set up, a server nothing provides and, once Check has
	// run, its tools, a sign-in or its model's server; once Check has run, a
	// program's secret that isn't stored; for any kind, a permission it needs
	// that isn't granted (or hasn't been checked yet).
	Problems []Problem
	// Tools are an LLM routine's allowlisted tools as a run gets them (Check).
	Tools []agent.CheckedTool
	// Warnings don't keep it from running, but want fixing: an LLM routine
	// without an outcome contract (written before they were required).
	Warnings []string

	trustFix string
}

// All is everything that keeps it from running for real, with the
// command that fixes each: its settings (then nothing else was checked),
// its problems, and why it isn't trusted.
func (rd Readiness) All() []Problem {
	if rd.ConfigErr != nil {
		return []Problem{{Text: rd.ConfigErr.Error()}}
	}
	all := slices.Clone(rd.Problems)
	switch {
	case rd.TrustErr != nil:
		all = append(all, Problem{Text: rd.TrustErr.Error()})
	case rd.Untrusted != "":
		all = append(all, Problem{Text: rd.Untrusted, Fix: rd.trustFix, Trust: true})
	}
	return all
}

// Problem is something that keeps a routine from running, with the
// command that fixes it ("" when its file or settings need editing).
type Problem struct {
	Text, Fix string
	// Permission is the permission it's about, when it's one that isn't
	// granted or hasn't been checked; when it isn't granted, Open is the
	// address of the OS's settings page that turns it on ("" where there's
	// none) and `permissions request <permission>` asks for it.
	Permission, Open string
	// Watcher is a hook's watcher, when it's that watcher that's wrong
	// (failing, untrusted, paused, a permission only it needs): Text then
	// says it about the hook, "its watcher <name> …" (see AboutWatcher).
	Watcher string
	// Trust is true for one turning it on fixes (`trust --yes --resume`):
	// it, or its hook's watcher, isn't trusted (never, or not since it
	// changed). Setup lists those, rather than each being a reason.
	Trust bool
}

// Err is the problem as an error, with its fix.
func (p Problem) Err() error {
	if p.Fix == "" {
		return errors.New(p.Text)
	}
	return fmt.Errorf("%s: `%s`", p.Text, p.Fix)
}

// OnlyTrust is whether problems are all ones turning it on fixes (and
// there are some).
func OnlyTrust(problems []Problem) bool {
	for _, p := range problems {
		if !p.Trust {
			return false
		}
	}
	return len(problems) > 0
}

// AboutWatcher is a problem with a hook's watcher said about the watcher
// ("keys is paused", not "its watcher keys is paused"); "" for any other.
func (p Problem) AboutWatcher() string {
	if p.Watcher == "" {
		return ""
	}
	return strings.TrimPrefix(p.Text, "its watcher ")
}

// Assess checks what can be checked without connecting to anything: its
// settings resolve, what its kind checks (an LLM routine's folder, built-in
// tools, model and servers), and whether it's trusted.
func (a *App) Assess(x Runnable) Readiness {
	rd := Readiness{trustFix: TrustCommand(x)}
	if rd.Config, rd.ConfigErr = x.runConfig(a); rd.ConfigErr != nil {
		return rd
	}
	rd.Problems = append(x.problems(a), PermissionProblems(x.Name(), a.Permissions(x))...)
	rd.Untrusted, rd.TrustErr = a.Untrusted(x)
	if outcomeUndeclared(x) {
		rd.Warnings = append(rd.Warnings, routines.ErrNoOutcome.Error()+
			"; until it does, it can report only done or failed, told nothing of what done means")
	}
	return rd
}

// Check adds what connecting or the secret store finds: an LLM routine's
// servers and their tools, sign-ins and its model's server (see CheckTools,
// CheckModel); a program's secrets.
func (rd *Readiness) Check(ctx context.Context, a *App, x Runnable) {
	if rd.ConfigErr == nil {
		x.check(ctx, a, rd)
	}
}

// outcomeUndeclared is an LLM routine or hook without an outcome contract.
func outcomeUndeclared(x Runnable) bool {
	switch v := x.(type) {
	case *llmRoutine:
		return !v.r.Outcome.Declared()
	case *hook:
		return v.h.Prompt != nil && !v.h.Prompt.Outcome.Declared()
	}
	return false
}
