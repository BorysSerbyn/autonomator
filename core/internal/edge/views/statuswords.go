package views

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func statusSummary(s *runstatus.Status) string {
	for _, why := range s.Reasons {
		if why.Health == s.Health {
			return why.Text
		}
	}
	switch {
	case s.Health == runstatus.HealthOK:
		return "All good"
	case s.Paused:
		return "Paused"
	}
	return "No " + edge.Nouns + " enabled"
}

func treeNodeSummary(n runstatus.Node) string {
	for _, why := range slices.Concat(n.Problems, n.ProblemsBelow) {
		if why.Health == n.Status.Health {
			return why.Text
		}
	}
	switch {
	case n.Status.Health == runstatus.HealthOK:
		return "All good"
	case isOfKind(n.Key, automationPrefix):
		return "Paused"
	}
	return "No " + edge.Nouns + " enabled"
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
	r.Text = cmp.Or(r.Text, r.StateText)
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
	run(e.LastRun)
	if e.OldestGap != nil {
		Gap(e.OldestGap)
	}
	catchingUp(e.CatchingUp)
}

func Listed(n *notifications.ListedNotification) {
	n.Icon = edge.Icon(n.Section, n.Source == notifications.SourceRun)
}
