package history

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const EventsCap = 256 << 10

type Entry struct {
	runstatus.Run
	Inputs        map[string]any        `json:"inputs,omitempty" desc:"Inputs it ran with (e.g. today, since): what the run covered."`
	Result        *llm.Result           `json:"result,omitempty" desc:"Result is the agent's result, for a prompt's runs that got as far as\nthe model."`
	Program       *programs.Execution   `json:"program,omitempty" desc:"Program is how a program's run went, for runs that got as far as\nstarting it."`
	Events        []occurrence.Observed `json:"events,omitempty" desc:"Events are what a run on events was for: the event (a batch: the\nevents) its stream printed, or the sample it was run with; a batch's\nnewest, up to EventsCap of them."`
	EventsNotKept int                   `json:"eventsNotKept,omitempty" desc:"EventsNotKept is how many of a batch's oldest events weren't kept, past EventsCap."`
	EventsNamed   []string              `json:"eventsNamed,omitempty" desc:"EventsNamed names the events that weren't kept, each as stream:id. A\nrun recorded by an older version has only their number."`
	PlanLimit     *usage.LimitHit       `json:"planLimit,omitempty" desc:"PlanLimit is the limit of the Claude plan a prompt's run was stopped by."`
	Unpriced      string                `json:"unpriced,omitempty" desc:"Unpriced is the model a prompt's run used that has no price, so its cost isn't known."`
	Counted       bool                  `json:"counted,omitempty" desc:"Counted is true for a run its rate counts: one the daemon let through\non its schedule or its events, or dropped for its rate or for the runs\nof it waiting already."`
	StandsAlone   bool                  `json:"standsAlone,omitempty" desc:"StandsAlone is true when each run of the automation counted (each-run:\nstands-alone) as this one was queued."`
	AskedAt       *time.Time            `json:"askedAt,omitempty" desc:"AskedAt is when the catch-up was asked for, for a run that catches up on a gap."`
}

func (e Entry) Filed() (id string, at time.Time) {
	if _, id, _ = strings.Cut(e.ID, "/"); id != "" {
		at, _ = archive.Stamped(id)
		return id, occurrence.Later(at, e.StartedAt)
	}
	return "", e.notBefore()
}

func (e *Entry) notBefore() (at time.Time) {
	at = occurrence.Later(e.StartedAt, *cmp.Or(e.AskedAt, &e.StartedAt))
	if is, _ := e.WhatFor(); is.Time != nil {
		at = occurrence.Later(at, *is.Time)
	}
	for _, ev := range e.Events {
		at = occurrence.Later(at, ev.Heard)
	}
	return at
}

func (e *Entry) CameAt() time.Time { return *cmp.Or(e.QueuedAt, &e.StartedAt) }

func (e Entry) FiledAs(id string) Entry {
	e.ID = e.Hook + "/" + id
	return e.withinTheCap()
}

type Summary struct {
	runstatus.Run
	ToolCalls int     `json:"toolCalls,omitempty"`
	Model     string  `json:"model,omitempty" desc:"Model is the exact model it ran on, where the provider says it."`
	CostUSD   float64 `json:"costUsd,omitempty" desc:"CostUSD is the run's cost at API list prices: runs on Anthropic's API only (a Claude\nplan's runs have no cost)."`
}

func (e Entry) Shown() Entry {
	e.Health, e.Reason = e.Outcome.Health(), words.Clip(e.Reason, words.LineCap)
	return e
}

func (e Entry) summary() Summary {
	s := Summary{Run: e.Run}
	if r := e.Result; r != nil {
		s.ToolCalls, s.Model, s.CostUSD, s.Backend = r.ToolCalls, r.Model, r.CostUSD, cmp.Or(r.Backend, s.Backend)
	}
	return s
}

func (e Entry) withinTheCap() Entry {
	if e.mayBeAGap() {
		return e
	}
	return e.Cut()
}

func (e *Entry) mayBeAGap() bool {
	return e.StandsAlone && e.IsDue() && e.Outcome != runstatus.OutcomeSuccess
}

func (e Entry) Cut() Entry {
	size := 0
	for i := len(e.Events) - 1; i >= 0; i-- {
		b, _ := json.Marshal(e.Events[i])
		if size += len(b); size > EventsCap && i < len(e.Events)-1 {
			e.OnlyNames(e.Events[:i+1]...)
			e.Events = e.Events[i+1:]
			return e
		}
	}
	return e
}

func (e *Entry) OnlyNames(evs ...occurrence.Observed) {
	e.EventsNamed, e.EventsNotKept = slices.Clone(e.EventsNamed), e.EventsNotKept+len(evs)
	for _, ev := range evs {
		e.EventsNamed = append(e.EventsNamed, ev.Key())
	}
}

func (e *Entry) Qualify(remote string) {
	e.ID, e.Hook, e.Folder = runstatus.Qualified(remote, e.ID), runstatus.Qualified(remote, e.Hook), ""
}

func (e *Entry) Public() *Entry {
	public := &Entry{Run: e.Run}
	public.SessionID, public.Folder, public.Backend, public.Extra = "", "", "", ""
	if r := e.Result; r != nil {
		public.Result = &llm.Result{Text: r.Text, Outcome: r.Outcome, Reason: r.Reason}
	}
	if p := e.Program; p != nil {
		public.Program = &programs.Execution{ExitCode: p.ExitCode, Summary: p.Summary}
	}
	return public
}

func (e *Entry) WriteText(w io.Writer) {
	fmt.Fprintf(w, "%s\n", e.ID)
	fmt.Fprintf(w, "  trigger   %s\n", e.Origin)
	if e.For != nil && e.Origin != occurrence.Manual {
		fmt.Fprintf(w, "  for       %s\n", e.For.Local().Format("Mon Jan 2 15:04"))
	}
	fmt.Fprintf(w, "  started   %s\n", e.StartedAt.Local().Format("Mon Jan 2 15:04:05"))
	if e.FinishedAt != nil {
		fmt.Fprintf(w, "  finished  %s (%s)\n", e.FinishedAt.Local().Format("15:04:05"), e.FinishedAt.Sub(e.StartedAt).Round(time.Second))
	}
	fmt.Fprintf(w, "  outcome   %s\n", e.Outcome)
	if e.Result != nil && e.Result.Output != nil {
		if b, err := json.MarshalIndent(e.Result.Output, "            ", "  "); err == nil {
			fmt.Fprintf(w, "  output    %s\n", b)
		}
	}
	if e.SessionID != "" {
		fmt.Fprintf(w, "  session   %s\n", e.SessionID)
	}
	if e.Reason != "" {
		fmt.Fprintf(w, "  reason    %s\n", e.Reason)
	}
	if e.Extra != "" {
		fmt.Fprintf(w, "  extra     %s\n", e.Extra)
	}
	for _, k := range []string{"today", "since"} {
		if v, ok := e.Inputs[k]; ok {
			fmt.Fprintf(w, "  %-9s %v\n", k, v)
		}
	}
	if p := e.Program; p != nil {
		fmt.Fprintf(w, "\n[program · exit %d]\n", p.ExitCode)
		if p.Summary != "" {
			fmt.Fprintf(w, "  summary   %s\n", p.Summary)
		}
		if out := strings.TrimSpace(p.Output); out != "" {
			fmt.Fprintf(w, "\n%s\n", out)
		}
		if p.OutputTruncated {
			fmt.Fprintln(w, "[output past this isn't kept]")
		}
		for _, n := range p.Notified {
			fmt.Fprintf(w, "  notified  %s\n", n)
		}
		for _, n := range p.NotifyProblems {
			fmt.Fprintf(w, "  notify    %s\n", n)
		}
	}
	r := e.Result
	if r == nil {
		return
	}
	fmt.Fprintf(w, "\n[%s]\n", r.Summary())
	if r.Case != "" {
		fmt.Fprintf(w, "  case      %s\n", r.Case)
	}
	if r.Evidence != "" {
		fmt.Fprintf(w, "  evidence  %s\n", r.Evidence)
	}
	if len(r.Calls) > 0 {
		writeCalls(w, r.Calls, r.CallsNotKept)
	}
	if text := strings.TrimSpace(r.Text); text != "" {
		fmt.Fprintf(w, "\n%s\n", text)
	}
}

func writeCalls(w io.Writer, calls []llm.Call, notKept int) {
	fmt.Fprintf(w, "\ntool calls (%d):\n", notKept+len(calls))
	if notKept > 0 {
		fmt.Fprintf(w, "  [the first %d aren't kept]\n", notKept)
	}
	for i, c := range calls {
		at := ""
		if c.At != nil {
			at = c.At.Local().Format("15:04:05") + " "
		}
		kind := ""
		switch {
		case c.Intercepted:
			kind = " [write, intercepted: dry run]"
		case c.Write:
			kind = " [write]"
		}
		args, _ := json.Marshal(c.Args)
		if c.ArgsSize > 0 {
			args = fmt.Appendf(nil, "[arguments not kept: %d bytes]", c.ArgsSize)
		}
		fmt.Fprintf(w, "  %d. %s%s%s %s\n", notKept+i+1, at, c.Tool, kind, args)
		out, label := c.Result, "→"
		if c.Error != "" {
			out, label = c.Error, "✗"
		}
		if out != "" {
			fmt.Fprintf(w, "     %s %s\n", label, strings.ReplaceAll(strings.TrimSpace(out), "\n", "\n       "))
		}
		if c.Truncated {
			fmt.Fprintf(w, "     [clipped: %d of %d bytes kept]\n", len(out), c.ResultSize)
		}
	}
}
