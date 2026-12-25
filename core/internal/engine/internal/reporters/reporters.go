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
	About string `json:"about,omitempty"`
	Red   bool   `json:"red,omitempty"`
}

func (n Notice) FiledAs(id string) Notice {
	n.ID = id
	return n
}

func Told(heard *runstatus.Snapshot, toldRed []string) []Notice {
	var out []Notice
	reaching := heard.Reaching()
	for _, n := range heard.Nodes {
		if heard.Held[n.Key] {
			continue
		}
		var why *runstatus.Reason
		well := n.Status.Health != runstatus.HealthNone
		for _, p := range n.Problems {
			if p.Health != runstatus.HealthError || p.Quiet {
				continue
			}
			well = false
			if why == nil && p.From == "" && (causes(reaching, n) || !p.Setup && slices.Contains(reaching, p)) {
				why = &p
			}
		}
		switch told := slices.Contains(toldRed, n.Key); {
		case why != nil && !told:
			out = append(out, turnedRed(n, why, heard))
		case told && well:
			out = append(out, recovered(n, heard))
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
		before[n.Key] = n
	}
	var lines []string
	for _, n := range is.Nodes {
		if is.Held[n.Key] {
			continue
		}
		old, known := before[n.Key]
		if known && (off(old) != off(n) || !slices.Equal(texts(old), texts(n))) || !known && len(n.Problems) > 0 {
			lines = append(lines, changeLine(old, n, known))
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

func causes(reaching []runstatus.Reason, n runstatus.Node) bool {
	return slices.ContainsFunc(reaching, func(p runstatus.Reason) bool { return p.From == n.Key })
}

func turnedRed(n runstatus.Node, why *runstatus.Reason, heard *runstatus.Snapshot) Notice {
	body := why.Fix
	if e := heard.Row(n.Name); n.Target.Run != "" && !n.Target.Gaps && e.LastRun != nil && e.LastRun.Reason != "" {
		body = e.LastRun.Reason
	}
	return Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: why.Text, Body: notifications.SystemBody(body), Target: n.Target}, About: n.Key, Red: true}
}

func recovered(n runstatus.Node, heard *runstatus.Snapshot) Notice {
	target := n.Target
	if e := heard.Row(n.Target.Hook); e.LastRun != nil {
		target = runstatus.Target{Hook: e.Name, Section: e.Section, Run: e.LastRun.ID}.Aimed("")
	}
	return Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: n.Name + " recovered", Target: target}, About: n.Key}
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
