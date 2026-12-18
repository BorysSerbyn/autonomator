package reactors

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Outward interface {
	Notify(n notifications.Notification) (told bool)
	Log(line string)
}

type Verdict struct {
	Health   runstatus.Health `json:"health"`
	Problems []string         `json:"problems,omitempty"`
	Red      bool             `json:"red,omitempty"`
	Told     bool             `json:"told,omitempty"`
}

type Memory map[string]Verdict

type Reactor func(was Memory, heard *runstatus.Status, out Outward) Memory

func Notifying(was Memory, heard *runstatus.Status, out Outward) Memory {
	return remembering(was, heard, func(n runstatus.Node, old Verdict, _ bool) Verdict {
		why, unseen := red(n, heard)
		if why == nil && unseen && was != nil {
			return old
		}
		is := Verdict{Red: why != nil}
		switch {
		case was == nil || !n.Notifies:
		case is.Red && !old.Red:
			is.Told = out.Notify(turnedRed(n, heard))
		case is.Red:
			is.Told = old.Told
		case old.Told && n.Health == runstatus.HealthOK:
			out.Notify(recovered(n, heard))
		default:
			is.Told = old.Told && n.Health != runstatus.HealthOK
		}
		return is
	})
}

func Logging(was Memory, heard *runstatus.Status, out Outward) Memory {
	return remembering(was, heard, func(n runstatus.Node, old Verdict, known bool) Verdict {
		is := Verdict{Health: n.Health}
		for _, p := range n.Problems {
			is.Problems = append(is.Problems, p.Text)
		}
		if was != nil && (known && (old.Health != is.Health || !slices.Equal(old.Problems, is.Problems)) || !known && len(is.Problems) > 0) {
			out.Log(changeLine(n.Key, old, is, known))
		}
		return is
	})
}

func remembering(was Memory, heard *runstatus.Status, judge func(n runstatus.Node, old Verdict, known bool) Verdict) Memory {
	if len(heard.Nodes) == 0 {
		return was
	}
	is := Memory{}
	for _, n := range heard.Nodes {
		if _, seen := is[n.Key]; seen {
			continue
		}
		old, known := was[n.Key]
		if n.Held && known {
			is[n.Key] = old
			continue
		}
		is[n.Key] = judge(n, old, known)
	}
	return is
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

func turnedRed(n runstatus.Node, heard *runstatus.Status) notifications.Notification {
	why, _ := red(n, heard)
	body := why.Fix
	if e := heard.Entry(n.Name); n.Target.Run != "" && !n.Target.Gaps && e.LastRun != nil && e.LastRun.Reason != "" {
		body = e.LastRun.Reason
	}
	return notifications.Notification{Source: notifications.SourceSystem, Title: why.Text, Body: notifications.SystemBody(body), Target: n.Target}
}

func recovered(n runstatus.Node, heard *runstatus.Status) notifications.Notification {
	target := n.Target
	if e := heard.Entry(n.Name); e.LastRun != nil && e.Remote == "" {
		target = runstatus.Target{Hook: e.Name, Section: e.Section, Run: e.LastRun.ID}.Aimed("")
	}
	return notifications.Notification{Source: notifications.SourceSystem, Title: n.Name + " recovered", Target: target}
}

func changeLine(key string, old, is Verdict, known bool) string {
	from := string(old.Health)
	if !known {
		from = "new"
	}
	line := fmt.Sprintf("status: %s %s → %s", key, from, is.Health)
	if added := missing(is.Problems, old.Problems); len(added) > 0 {
		line += "; appeared: " + strings.Join(added, "; ")
	}
	if gone := missing(old.Problems, is.Problems); len(gone) > 0 {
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
