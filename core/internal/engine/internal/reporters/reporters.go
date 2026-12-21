package reporters

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type verdict struct {
	health   runstatus.Health
	problems []string
}

type Notice struct {
	notifications.Notification
	Problem, Recovered string
}

func Told(heard *runstatus.Status, toldRed []string) []Notice {
	var out []Notice
	seen := map[string]bool{}
	for _, n := range heard.Nodes {
		if seen[n.Key] || n.Held || !n.Notifies {
			continue
		}
		seen[n.Key] = true
		why, unseen := red(n, heard)
		switch told := slices.Contains(toldRed, n.Key); {
		case why != nil && !told:
			out = append(out, turnedRed(n, why, heard))
		case why == nil && told && !unseen && n.Health == runstatus.HealthOK:
			out = append(out, recovered(n, heard))
		}
	}
	return out
}

func Logged(was, is *runstatus.Status) []string {
	if was == nil {
		return nil
	}
	before := map[string]verdict{}
	for _, n := range was.Nodes {
		before[n.Key] = verdictOf(n)
	}
	var lines []string
	seen := map[string]bool{}
	for _, n := range is.Nodes {
		if seen[n.Key] || n.Held {
			continue
		}
		seen[n.Key] = true
		old, known := before[n.Key]
		now := verdictOf(n)
		if known && (old.health != now.health || !slices.Equal(old.problems, now.problems)) || !known && len(now.problems) > 0 {
			lines = append(lines, changeLine(n.Key, old, now, known))
		}
	}
	return lines
}

func verdictOf(n runstatus.Node) verdict {
	v := verdict{health: n.Health}
	for _, p := range n.Problems {
		v.problems = append(v.problems, p.Text)
	}
	return v
}

func red(n runstatus.Node, heard *runstatus.Status) (why *runstatus.Reason, unseen bool) {
	for _, p := range n.Problems {
		switch {
		case p.Health != runstatus.HealthError || p.Setup:
		case slices.Contains(heard.Reasons, p):
			return &p, false
		default:
			unseen = true
		}
	}
	return nil, unseen
}

func turnedRed(n runstatus.Node, why *runstatus.Reason, heard *runstatus.Status) Notice {
	body := why.Fix
	if e := heard.Entry(n.Name); n.Target.Run != "" && !n.Target.Gaps && e.LastRun != nil && e.LastRun.Reason != "" {
		body = e.LastRun.Reason
	}
	return Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: why.Text, Body: notifications.SystemBody(body), Target: n.Target}, Problem: n.Key}
}

func recovered(n runstatus.Node, heard *runstatus.Status) Notice {
	target := n.Target
	if e := heard.Entry(n.Name); e.LastRun != nil && e.Remote == "" {
		target = runstatus.Target{Hook: e.Name, Section: e.Section, Run: e.LastRun.ID}.Aimed("")
	}
	return Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: n.Name + " recovered", Target: target}, Recovered: n.Key}
}

func changeLine(key string, old, is verdict, known bool) string {
	from := string(old.health)
	if !known {
		from = "new"
	}
	line := fmt.Sprintf("status: %s %s → %s", key, from, is.health)
	if added := missing(is.problems, old.problems); len(added) > 0 {
		line += "; appeared: " + strings.Join(added, "; ")
	}
	if gone := missing(old.problems, is.problems); len(gone) > 0 {
		line += "; cleared: " + strings.Join(gone, "; ")
	}
	return line
}

func missing(from, in []string) []string {
	var out []string
	for _, p := range from {
		if !slices.Contains(in, p) {
			out = append(out, p)
		}
	}
	return out
}

func Updated(was, is *runstatus.Status) []notifications.Notification {
	u := is.Updated
	if u == nil || was != nil && was.Updated != nil && was.Updated.At.Equal(u.At) {
		return nil
	}
	body := "Click to see what's new."
	if u.Automatic {
		body = "Installed automatically. " + body
	}
	return []notifications.Notification{{Source: notifications.SourceSystem, Target: runstatus.Target{Action: "show-updates"},
		Title: u.Text, Body: body}}
}

func CaughtUp(was, is *runstatus.Status) []notifications.Notification {
	var out []notifications.Notification
	for _, e := range is.Entries {
		c := e.CaughtUp
		if c == nil {
			continue
		}
		if w := was.Entry(e.Name).CaughtUp; w != nil && w.StartedAt.Equal(c.StartedAt) {
			continue
		}
		taken := c.Done + c.Failed + c.Left
		title := fmt.Sprintf("Caught up %d of %d", c.Done, taken)
		if c.Stopped {
			title = fmt.Sprintf("Stopped: caught up %d of %d, %d not run", c.Done, taken, c.Left)
		}
		if c.Failed > 0 {
			title += fmt.Sprintf("; %d failed", c.Failed)
		}
		out = append(out, notifications.Notification{Source: notifications.SourceSystem, Title: e.Name + ": " + title,
			Body: runstatus.GapCount(e.Gaps) + " gaps left.", Target: runstatus.Target{Hook: e.Name, Section: e.Section, Gaps: true}})
	}
	return out
}
