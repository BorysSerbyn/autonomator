package reporters

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Notice struct {
	notifications.Notification
	Problem, Recovered string
}

func Told(heard *runstatus.Snapshot, toldRed []string) []Notice {
	var out []Notice
	seen := map[string]bool{}
	for _, n := range heard.Nodes {
		if seen[n.Key] || n.Held || !n.Notifies {
			continue
		}
		seen[n.Key] = true
		why := red(n.Node, heard)
		switch told := slices.Contains(toldRed, n.Key); {
		case why != nil && !told:
			out = append(out, turnedRed(n.Node, why, heard))
		case told && len(n.Problems) == 0 && n.Status.Health != runstatus.HealthNone:
			out = append(out, recovered(n.Node, heard))
		}
	}
	return out
}

func Logged(was, is *runstatus.Snapshot) []string {
	if was == nil {
		return nil
	}
	before := map[string]runstatus.Node{}
	for _, n := range was.Nodes {
		before[n.Key] = n.Node
	}
	var lines []string
	seen := map[string]bool{}
	for _, n := range is.Nodes {
		if seen[n.Key] || n.Held {
			continue
		}
		seen[n.Key] = true
		old, known := before[n.Key]
		if known && (off(old) != off(n.Node) || !slices.Equal(texts(old), texts(n.Node))) || !known && len(n.Problems) > 0 {
			lines = append(lines, changeLine(old, n.Node, known))
		}
	}
	return lines
}

func off(n runstatus.Node) bool { return n.Status.Health == runstatus.HealthNone }

func texts(n runstatus.Node) []string {
	var out []string
	for _, p := range n.Problems {
		out = append(out, p.Text)
	}
	return out
}

func red(n runstatus.Node, heard *runstatus.Snapshot) *runstatus.Reason {
	reaching := heard.Reaching()
	for _, p := range n.Problems {
		if p.Health == runstatus.HealthError && !p.Setup && slices.Contains(reaching, p) {
			return &p
		}
	}
	return nil
}

func turnedRed(n runstatus.Node, why *runstatus.Reason, heard *runstatus.Snapshot) Notice {
	body := why.Fix
	if e := heard.Row(n.Name); n.Target.Run != "" && !n.Target.Gaps && e.LastRun != nil && e.LastRun.Reason != "" {
		body = e.LastRun.Reason
	}
	return Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: why.Text, Body: notifications.SystemBody(body), Target: n.Target}, Problem: n.Key}
}

func recovered(n runstatus.Node, heard *runstatus.Snapshot) Notice {
	target := n.Target
	if e := heard.Row(n.Name); e.LastRun != nil && e.Remote == "" {
		target = runstatus.Target{Hook: e.Name, Section: e.Section, Run: e.LastRun.ID}.Aimed("")
	}
	return Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: n.Name + " recovered", Target: target}, Recovered: n.Key}
}

func changeLine(old, is runstatus.Node, known bool) string {
	from := string(old.Status.Health)
	if !known {
		from = "new"
	}
	line := fmt.Sprintf("status: %s %s → %s", is.Key, from, is.Status.Health)
	if added := missing(texts(is), texts(old)); len(added) > 0 {
		line += "; appeared: " + strings.Join(added, "; ")
	}
	if gone := missing(texts(old), texts(is)); len(gone) > 0 {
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

func Updated(was, is *runstatus.Snapshot) []notifications.Notification {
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

func CaughtUp(was, is *runstatus.Snapshot) []notifications.Notification {
	var out []notifications.Notification
	for _, e := range is.Rows {
		c := e.CaughtUp
		if c == nil {
			continue
		}
		if w := was.Row(e.Name).CaughtUp; w != nil && w.StartedAt.Equal(c.StartedAt) {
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
