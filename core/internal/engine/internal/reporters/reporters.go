package reporters

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Notice struct {
	notifications.Notification
	About string    `json:"about,omitempty"`
	Red   bool      `json:"red,omitempty"`
	Heard time.Time `json:"heard,omitzero"`
}

func (n Notice) Says() string {
	if n.Red {
		return n.About + " is red"
	}
	return n.About + " recovered"
}

func (n Notice) FiledAs(id string) Notice {
	n.ID = id
	return n
}

type Memory struct {
	Notices []Notice
	Since   time.Time
}

func (m Memory) Red(key string) bool {
	return slices.ContainsFunc(m.Notices, func(n Notice) bool { return n.Red && n.About == key })
}

func (m Memory) stopWasTold(run *runstatus.Run) bool {
	ended := run.StartedAt
	if run.FinishedAt != nil {
		ended = *run.FinishedAt
	}
	return ended.Before(m.Since) || slices.ContainsFunc(m.Notices, func(n Notice) bool {
		return n.About == run.StoppedBy && (n.Red || n.Heard.After(ended))
	})
}

func Told(heard *runstatus.Snapshot, told Memory) []Notice {
	red, toTell := map[string]*runstatus.Reason{}, map[string]*runstatus.Reason{}
	stopsARun := map[string]bool{}
	for _, n := range heard.Nodes {
		for _, p := range n.Problems {
			stopsARun[p.StoppedBy] = true
		}
	}
	for _, n := range heard.Nodes {
		for _, p := range n.Problems {
			if p.Health == runstatus.HealthError && (!p.Quiet || stopsARun[n.Key]) && red[n.Key] == nil {
				red[n.Key] = &p
			}
		}
	}
	reaching := heard.Reaching()
	for _, n := range heard.Nodes {
		for _, p := range n.Problems {
			if p.Health != runstatus.HealthError || p.Quiet || p.Setup || !slices.Contains(reaching, p) {
				continue
			}
			at, why := n.Key, &p
			if p.StoppedBy != "" {
				if p.Failed == nil || heard.Held[p.StoppedBy] || told.stopWasTold(p.Failed) {
					continue
				}
				if stops := red[p.StoppedBy]; stops != nil {
					at, why = p.StoppedBy, stops
				}
			}
			if toTell[at] == nil {
				toTell[at] = why
			}
		}
	}
	var out []Notice
	for _, n := range heard.Nodes {
		switch why := toTell[n.Key]; {
		case heard.Held[n.Key]:
		case why != nil && !told.Red(n.Key):
			out = append(out, turnedRed(n, why, heard))
		case told.Red(n.Key) && red[n.Key] == nil && n.Status.Health != runstatus.HealthNone:
			out = append(out, recovered(n, heard))
		}
	}
	return out
}

func Logged(was, is *runstatus.Snapshot, red []TurnedRed) (lines []string) {
	before := nodesOf(was)
	for _, n := range is.Nodes {
		if (was == nil || is.Held[n.Key]) && !slices.ContainsFunc(red, func(r TurnedRed) bool { return r.Has(n.Key) }) {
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

func turnedRed(n runstatus.Node, why *runstatus.Reason, heard *runstatus.Snapshot) Notice {
	body := why.Fix
	if why.Failed != nil && why.Failed.Reason != "" {
		body = why.Failed.Reason
	}
	return Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: why.Text, Body: notifications.SystemBody(body), Target: why.Target}, About: n.Key, Red: true, Heard: heard.UpdatedAt}
}

func recovered(n runstatus.Node, heard *runstatus.Snapshot) Notice {
	target := n.Target
	if e := heard.Row(n.Target.Hook); e.LastRun != nil {
		target = runstatus.Target{Hook: e.Name, Section: e.Section, Run: e.LastRun.ID}.Aimed("")
	}
	return Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: n.Name + " recovered", Target: target}, About: n.Key, Heard: heard.UpdatedAt}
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
