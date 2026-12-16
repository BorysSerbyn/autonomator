package engine

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type statuses struct {
	Nodes map[string]nodeStatus `json:"nodes"`
}

type nodeStatus struct {
	Health   runstatus.Health `json:"health"`
	Problems []string         `json:"problems,omitempty"`
	Red      bool             `json:"red,omitempty"`
	Told     bool             `json:"told,omitempty"`
}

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
	was, fresh := readStatuses(a.Layout)
	is := statuses{Nodes: map[string]nodeStatus{}}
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
			logf("%s", changeLine(key, old, st, known))
		}
		is.Nodes[key] = st
	}
	walk(top, visit)
	for _, n := range top.paused {
		visit(n)
	}
	if !fresh && maps.EqualFunc(was.Nodes, is.Nodes, func(x, y nodeStatus) bool {
		return x.Health == y.Health && x.Red == y.Red && x.Told == y.Told && slices.Equal(x.Problems, y.Problems)
	}) {
		return nil
	}
	var errs []error
	for _, n := range notes {
		if err := applyHere(a, &notified{Notification: notifications.New(n, now)}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(append(errs, atomicfile.Save(a.Layout.State(), map[string]statuses{statusesKey: is}))...)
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

func changeLine(key string, old, is nodeStatus, known bool) string {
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

const statusesKey = "statuses"

func readStatuses(l Layout) (statuses, bool) {
	s, err := atomicfile.ReadStates(l.State())
	if err != nil {
		return statuses{Nodes: map[string]nodeStatus{}}, true
	}
	v, err := atomicfile.Load[statuses](s, statusesKey)
	if err != nil || v.Nodes == nil {
		return statuses{Nodes: map[string]nodeStatus{}}, true
	}
	return v, false
}
