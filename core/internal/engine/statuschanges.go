package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type statuses struct {
	Nodes    map[string]nodeStatus `json:"nodes"`
	Unlogged []string              `json:"unlogged,omitempty"`
}

type nodeStatus struct {
	Health   runstatus.Health `json:"health"`
	Problems []string         `json:"problems,omitempty"`
	Red      bool             `json:"red,omitempty"`
	Told     bool             `json:"told,omitempty"`
}

const unloggedKept = 500

func nodeStatusOf(n Node) nodeStatus {
	st := nodeStatus{Health: runstatus.HealthOK}
	if a, ok := n.(*automation); ok {
		s := a.state.Load()
		st.Health, _ = s.ran.Calm(s.at)
	}
	worst := map[problem.Severity]runstatus.Health{problem.Error: runstatus.HealthError, problem.Attention: runstatus.HealthAttention}
	for _, p := range n.Problems() {
		st.Problems = append(st.Problems, p.What.String())
		if p.Severity == problem.Error || st.Health != runstatus.HealthError {
			st.Health = worst[p.Severity]
		}
		st.Red = st.Red || p.Severity == problem.Error && !p.Setup
	}
	return st
}

func keyOf(n Node) (key string, notified bool) {
	switch n := n.(type) {
	case *automation, brokenHook:
		return "automation:" + n.Name(), true
	case object:
		return n.definition().called() + ":" + n.Name(), true
	case *appNode:
		return "core", false
	case *remoteNode:
		return "remote:" + n.Name(), false
	case *gatherer:
		return "gatherer:" + n.Name(), false
	}
	return "", false
}

func (a *App) noteChanges(top *appNode, s *runstatus.Status, now time.Time) error {
	tell := true
	if vals, err := a.Settings(); err == nil && !vals.Bool("runs.failure-notifications") {
		tell = false
	}
	was, fresh := readStatuses(a.Layout.Statuses())
	is := statuses{Nodes: map[string]nodeStatus{}, Unlogged: was.Unlogged}
	var notes []notifications.Notification
	visit := func(n Node) {
		key, notified := keyOf(n)
		if key == "" {
			return
		}
		if _, seen := is.Nodes[key]; seen {
			return
		}
		old, known := was.Nodes[key]
		if h, ok := n.(held); ok && h.held() && known {
			is.Nodes[key] = old
			return
		}
		st := nodeStatusOf(n)
		switch {
		case fresh:
		case st.Red && !old.Red:
			st.Told = tell && notified
			if st.Told {
				notes = append(notes, turnedRed(n, s))
			}
		case st.Red:
			st.Told = old.Told
		case old.Told && st.Health == runstatus.HealthOK && tell:
			notes = append(notes, recovered(n))
		default:
			st.Told = old.Told && st.Health != runstatus.HealthOK
		}
		if !fresh && (!known || old.Health != st.Health || !slices.Equal(old.Problems, st.Problems)) {
			is.Unlogged = append(is.Unlogged, changeLine(key, old, st, known, now))
		}
		is.Nodes[key] = st
	}
	walk(top, visit)
	for _, n := range top.paused {
		visit(n)
	}
	is.Unlogged = is.Unlogged[max(0, len(is.Unlogged)-unloggedKept):]
	if !fresh && maps.EqualFunc(was.Nodes, is.Nodes, func(x, y nodeStatus) bool {
		return x.Health == y.Health && x.Red == y.Red && x.Told == y.Told && slices.Equal(x.Problems, y.Problems)
	}) && len(is.Unlogged) == len(was.Unlogged) {
		return nil
	}
	var errs []error
	for _, n := range notes {
		if _, err := addNotification(a.Layout, n, func() time.Time { return now }); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(append(errs, atomicfile.WriteJSON(a.Layout.Statuses(), is))...)
}

func walk(top Node, visit func(Node)) {
	seen := map[Node]bool{}
	var down func(n Node)
	down = func(n Node) {
		if seen[n] {
			return
		}
		seen[n] = true
		visit(n)
		for _, b := range n.Below() {
			down(b)
		}
	}
	down(top)
}

func turnedRed(n Node, s *runstatus.Status) notifications.Notification {
	var why problem.Problem
	for _, p := range n.Problems() {
		if p.Severity == problem.Error && !p.Setup {
			why = p
			break
		}
	}
	body, target := why.Fix.String(), n.Target()
	if i := slices.IndexFunc(s.Entries, func(e runstatus.Entry) bool { return e.Name == n.Name() }); i >= 0 && target.Run != "" && !target.Gaps {
		if last := s.Entries[i].LastRun; last != nil && last.Reason != "" {
			body = last.Reason
		}
	}
	return notifications.Notification{Source: notifications.SourceSystem, Title: why.What.String(), Body: systemBody(body), Target: target}
}

func recovered(n Node) notifications.Notification {
	target := n.Target()
	if x, ok := n.(*automation); ok && x.state.Load().ran.LastRun != nil {
		target = runstatus.Target{Hook: x.Name(), Section: x.x.Section(), Run: x.state.Load().ran.LastRun.ID}.Aimed("")
	}
	return notifications.Notification{Source: notifications.SourceSystem, Title: n.Name() + " recovered", Target: target}
}

func changeLine(key string, old, is nodeStatus, known bool, now time.Time) string {
	from := string(old.Health)
	if !known {
		from = "new"
	}
	line := fmt.Sprintf("%s status: %s %s → %s", now.Format("2006-01-02 15:04:05"), key, from, is.Health)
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

func readStatuses(path string) (statuses, bool) {
	var s statuses
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &s) != nil || s.Nodes == nil {
		return statuses{Nodes: map[string]nodeStatus{}}, true
	}
	return s, false
}

func (a *App) logStatusChanges() {
	err := atomicfile.Locked(a.Layout.RunStatus(), func() error {
		s, fresh := readStatuses(a.Layout.Statuses())
		if fresh || len(s.Unlogged) == 0 {
			return nil
		}
		for _, line := range s.Unlogged {
			fmt.Fprintln(os.Stderr, line)
		}
		s.Unlogged = nil
		return atomicfile.WriteJSON(a.Layout.Statuses(), s)
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		logf("status changes: %v", err)
	}
}
