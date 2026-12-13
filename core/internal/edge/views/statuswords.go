package views

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func when(t, now time.Time) string { return words.Soon(t, now) }

func When(t, now time.Time) string { return when(t, now) }

func outcomeSaid(o runstatus.Outcome) string {
	switch o {
	case runstatus.OutcomeNeedsReauth:
		return "needs a sign-in"
	case runstatus.OutcomeMissed:
		return "missed its run"
	case runstatus.OutcomeSkipped:
		return "was skipped"
	case runstatus.OutcomeFailed:
		return "failed"
	case runstatus.OutcomeRunning:
		return "is running"
	case runstatus.OutcomeQueued:
		return "is waiting for its turn"
	case runstatus.OutcomeStopped:
		return "was stopped"
	}
	return "succeeded"
}

func gapsText(n int, oldest time.Time) string {
	at := oldest.Local().Format("Mon 2 Jan 15:04")
	if n == 1 {
		return "1 run to catch up, " + at
	}
	return fmt.Sprintf("%s runs to catch up, the oldest %s", runstatus.GapCount(n), at)
}

func remoteCheck(name string) string { return "`" + product.Command + " remotes check " + name + "`" }

func init() {
	fixed("scheduler-cant-work", "The scheduler can't work")
	format("finish-setup", "Finish Setup (%s to do)…")
	says("still-to-do", func(t said.Text) string { return "Still to do: " + strings.Join(t.Args, ", ") })
	fixed("needs-acknowledgement", "Needs acknowledgement")
	format("cant-run", "%s can't run")
	says("problems", func(t said.Text) string { return strings.Join(SayAll(t.Of), "; ") })
	says("didnt-start", func(t said.Text) string {
		return fmt.Sprintf("%s didn't start at %s", t.Arg(0), timeArg(t, 1).Local().Format("15:04"))
	})
	fixed("occurrence-passed", "Its occurrence passed without a run: the scheduler may be stuck.")
	format("stuck", "%s is stuck")
	fixed("past-deadline", "Its run is still going past its deadline.")
	says("outcome", func(t said.Text) string { return t.Arg(0) + " " + outcomeSaid(runstatus.Outcome(t.Arg(1))) })
	says("stream-failing", func(t said.Text) string {
		problems, listening := t.Of[:len(t.Of)-1], t.Of[len(t.Of)-1].Args
		verb := "listens"
		if len(listening) > 1 {
			verb = "listen"
		}
		return fmt.Sprintf("%s (%s %s to it)", strings.Join(SayAll(problems), "; "), words.And(listening), verb)
	})
	format("remote-has-a-problem", "%s has a problem")
	says("remote-unreachable", func(t said.Text) string {
		return fmt.Sprintf("%s can't be reached (since %s)", t.Arg(0), when(timeArg(t, 1), time.Now()))
	})
	says("remote-incompatible", func(t said.Text) string {
		return fmt.Sprintf("%s runs an incompatible version (since %s)", t.Arg(0), when(timeArg(t, 1), time.Now()))
	})
	format("remote-not-connected", "%s isn't connected")
	format("remote-scheduler-down", "%s's scheduler isn't running")
	says("fix", func(t said.Text) string {
		in := t.Inner(0)
		name := in.Arg(0)
		switch in.Kind {
		case "remote-unreachable":
			return "run `ssh " + in.Arg(2) + "` yourself to see why, then " + remoteCheck(name)
		case "remote-incompatible":
			return "update " + product.Name + " here or on " + name + ", so both speak the same protocol"
		case "remote-not-connected":
			return remoteCheck(name)
		case "remote-scheduler-down":
			return "`" + product.Command + " login-items start` on " + name
		}
		return ""
	})
	says("on-remote", func(t said.Text) string {
		text := t.Arg(1)
		if in := t.Inner(0); !in.IsZero() {
			text = Say(in)
		}
		return t.Arg(0) + ": " + text
	})
	fixed("paused", "Paused")
	fixed("needs-turning-on", "Needs turning on")
	says("running-since", func(t said.Text) string { return "Running since " + timeArg(t, 0).Local().Format("15:04") })
	fixed("waiting-for-its-turn", "Waiting for its turn")
	says("gaps", func(t said.Text) string {
		var n int
		_, _ = fmt.Sscan(t.Arg(0), &n)
		return gapsText(n, timeArg(t, 1))
	})
	fixed("runs-by-hand", "Runs by hand")
	fixed("waiting-for-events", "Waiting for events")
	says("next", func(t said.Text) string { return "Next: " + when(timeArg(t, 0), time.Now()) })
	says("permissions-changed", func(t said.Text) string { return "Permissions changed; " + lowerFirst(Say(t.Inner(0))) })
	fixed("interrupted", "interrupted: the scheduler stopped during the run")
	fixed("interrupted-waiting", "interrupted: the scheduler stopped while the run waited for its turn")
}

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
		parts = append(parts, r.Version)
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
		e.GapsText = gapsText(e.Gaps, e.OldestGap.At)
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
