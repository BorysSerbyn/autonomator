package views

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type UsageReport struct {
	Provider     string             `json:"provider,omitempty" desc:"Provider is the one it's the usage of: the one asked for, or of those enabled, the one most automations that are on run on. \"providers list\" has the usage of each."`
	Kind         string             `json:"kind" jsonschema:"enum=plan,enum=budget,enum=none" desc:"Kind is \"plan\" (claude-code: the Claude plan's usage against\nits usage-limit), \"budget\" (Anthropic's API: spend against its budgets) or \"none\"\n(a provider with no usage limit in the app, e.g. codex: no windows, never over)."`
	LimitPercent float64            `json:"limitPercent,omitempty" desc:"LimitPercent is the provider's usage-limit (plan)."`
	Windows      []UsageWindow      `json:"windows"`
	FetchedAt    *time.Time         `json:"fetchedAt,omitempty" desc:"FetchedAt is when the plan's usage was last read from Claude Code\n(plan); ReadError why the last try failed, when it did (the last\nreading still stands; with none, runs go ahead)."`
	ReadError    string             `json:"readError,omitempty"`
	RecordedAt   *time.Time         `json:"recordedAt,omitempty" desc:"RecordedAt is when Claude Code's status line last recorded the plan's\nusage (plan; the fallback while /usage can't be read)."`
	Models       []usage.ModelUsage `json:"models,omitempty" desc:"Models are single models' weekly limits (plan; shown, not applied)."`
	Over         bool               `json:"over" desc:"Over is true when either window is past its limit; Reason says which."`
	Reason       string             `json:"reason,omitempty"`
	Title        string             `json:"title" desc:"Title says what's measured, in words, to show above Windows (or alone,\nfor a provider with no usage limit); Notes are lines to show below them."`
	Notes        []string           `json:"notes,omitempty"`
	TitleInBody  bool               `json:"titleInBody,omitempty" desc:"TitleInBody is true when Title is all there is to say (a provider with no\nusage limit): show it in the card's body, not its header."`
}

type UsageWindow struct {
	Name        string     `json:"name" desc:"Name is \"session\" or \"weekly\" (plan), \"window\" or \"week\" (budget)."`
	Length      string     `json:"length" desc:"Length is the window's length (\"5h\", \"7d\")."`
	UsedPercent *float64   `json:"usedPercent,omitempty" desc:"UsedPercent is how much of the plan's limit is used, and ResetsAt when\nit resets (plan; absent: not known)."`
	ResetsAt    *time.Time `json:"resetsAt,omitempty"`
	SpentUSD    *float64   `json:"spentUsd,omitempty" desc:"SpentUSD is what runs spent in it, and BudgetUSD its budget (budget;\na budget of 0 is none)."`
	BudgetUSD   *float64   `json:"budgetUsd,omitempty"`
	Over        bool       `json:"over"`
	Label       string     `json:"label" desc:"Label names it in words (\"5h\", \"last 7d\"), and Text says where it\nstands (\"42%, resets Mon 15:04\", \"$1.20 of $5.00\")."`
	Text        string     `json:"text"`
	Caption     string     `json:"caption,omitempty" desc:"Caption is a line to show under it (\"Resets Today at 15:04.\")."`
}

func Usage(r usage.Report, now time.Time) UsageReport {
	out := UsageReport{Provider: r.Provider, Kind: r.Kind, LimitPercent: r.LimitPercent, Windows: []UsageWindow{}, FetchedAt: r.FetchedAt, ReadError: r.ReadError,
		RecordedAt: r.RecordedAt, Models: r.Models, Over: r.Over, Reason: r.Reason}
	for _, w := range r.Windows {
		out.Windows = append(out.Windows, usageWindow(w, now))
	}
	switch r.Kind {
	case usage.KindNone:
		out.Title, out.TitleInBody = "No usage limit with this provider: its usage can't be read, and its runs have no cost.", true
	case usage.KindPlan:
		out.Title = fmt.Sprintf("Limit: %g%% of the plan", r.LimitPercent)
		out.Notes = planNotes(r, now)
	}
	return out
}

func usageWindow(w usage.Window, now time.Time) UsageWindow {
	out := UsageWindow{Name: w.Name, Length: w.Length, UsedPercent: w.UsedPercent, ResetsAt: w.ResetsAt, SpentUSD: w.SpentUSD,
		BudgetUSD: w.BudgetUSD, Over: w.Over, Label: words.Capitalize(w.Name) + " (" + w.Length + ")"}
	switch {
	case w.SpentUSD != nil:
		out.Text, out.Caption = money(*w.SpentUSD), "No budget: spend here never stops runs."
		if w.BudgetUSD != nil && *w.BudgetUSD > 0 {
			out.Text, out.Caption = money(*w.SpentUSD)+" of "+money(*w.BudgetUSD), ""
		}
	case w.UsedPercent != nil && w.ResetsAt != nil:
		out.Text, out.Caption = fmt.Sprintf("%.0f%% used", *w.UsedPercent), "Resets "+words.When(*w.ResetsAt, now)+"."
	default:
		out.Text = "Not known"
	}
	return out
}

func planNotes(r usage.Report, now time.Time) []string {
	var notes []string
	for _, m := range r.Models {
		notes = append(notes, fmt.Sprintf("%s weekly: %.0f%% used, resets %s", m.Model, m.UsedPercent, words.When(m.ResetsAt, now)))
	}
	if len(r.Models) > 0 {
		notes = append(notes, "Single-model limits are shown only; runs don't stop on them.")
	}
	switch latest := latestOf(r.FetchedAt, r.RecordedAt); {
	case latest != nil:
		notes = append(notes, "As of "+words.When(*latest, now)+".")
	case len(r.Windows) == 0:
		notes = append(notes, "Not read yet.")
	}
	if r.ReadError != "" {
		notes = append(notes, "Couldn't read usage just now: "+r.ReadError)
	}
	return notes
}

func latestOf(times ...*time.Time) *time.Time {
	var latest *time.Time
	for _, t := range times {
		if t != nil && (latest == nil || t.After(*latest)) {
			latest = t
		}
	}
	return latest
}

func money(v float64) string { return fmt.Sprintf("$%.2f", v) }
