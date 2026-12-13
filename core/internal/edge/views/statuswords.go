package views

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func When(t, now time.Time) string { return words.Soon(t, now) }

func statusSummary(h runstatus.Health) string {
	switch h {
	case runstatus.HealthOK:
		return "All good"
	case runstatus.HealthNone:
		return "No " + edge.ClockNouns + " enabled"
	}
	return ""
}

func problem(p *runstatus.Problem) {
	if !p.Says.IsZero() {
		p.Text, p.Says = Say(p.Says), said.Text{}
	}
	if !p.FixSays.IsZero() {
		p.Fix, p.FixSays = Say(p.FixSays), said.Text{}
	}
}

func reason(r *runstatus.Reason) {
	if !r.Says.IsZero() {
		r.Text, r.Says = Say(r.Says), said.Text{}
	}
	if !r.DetailSays.IsZero() {
		r.Detail, r.DetailSays = Say(r.DetailSays), said.Text{}
	}
	Aim(&r.Target)
}

func run(r *runstatus.Run) {
	if r != nil && !r.ReasonSays.IsZero() {
		r.Reason, r.ReasonSays = Say(r.ReasonSays), said.Text{}
	}
}

func Gap(g *runstatus.Gap) {
	if !g.ReasonSays.IsZero() {
		g.Reason, g.ReasonSays = Say(g.ReasonSays), said.Text{}
	}
}

func remoteState(r runstatus.Remote, now time.Time) string {
	parts := []string{string(r.State)}
	if r.Version != "" {
		parts = append(parts, strings.TrimSpace(r.App+" "+r.Version))
	}
	if !r.Since.IsZero() {
		parts = append(parts, "since "+words.When(r.Since, now))
	}
	return strings.Join(parts, " · ")
}

func Remote(r *runstatus.Remote) {
	r.StateText = remoteState(*r, time.Now())
	for i := range r.Reasons {
		reason(&r.Reasons[i])
	}
}

func catchingUp(c *runstatus.CatchingUp) {
	if c == nil {
		return
	}
	c.Text = fmt.Sprintf("Caught up %d of %d", c.Done, c.Done+c.Failed+c.Left)
	if c.Failed > 0 {
		c.Text += fmt.Sprintf("; %d failed", c.Failed)
	}
}

func entryWords(e *runstatus.Entry) {
	for i := range e.Problems {
		problem(&e.Problems[i])
	}
	run(e.LastRun)
	if e.OldestGap != nil {
		Gap(e.OldestGap)
		e.GapsText = runstatus.GapsText(e.Gaps, e.OldestGap.At)
	}
	catchingUp(e.CatchingUp)
	if !e.SummarySays.IsZero() {
		e.Summary, e.SummarySays = Say(e.SummarySays), said.Text{}
	}
}

func Note(n *notifications.Notification) {
	if !n.Says.IsZero() {
		n.Title, n.Says = Say(n.Says), said.Text{}
	}
	if !n.BodySays.IsZero() {
		body := Say(n.BodySays)
		if r := []rune(body); len(r) > 240 {
			body = string(r[:240]) + "…"
		}
		n.Body, n.BodySays = body, said.Text{}
	}
	Aim(&n.Target)
}

func Listed(n *notifications.ListedNotification) {
	Note(&n.Notification)
	n.Icon = edge.Icon(n.Section, n.Source == notifications.SourceRun)
}
