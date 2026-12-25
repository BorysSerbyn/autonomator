package reporters

import (
	"fmt"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func tree(nodes ...runstatus.Node) *runstatus.Snapshot {
	head := runstatus.Node{Key: "core", Name: "autonomator", Status: runstatus.NodeStatus{Health: runstatus.HealthOK}}
	for _, n := range nodes {
		head.ProblemsBelow = append(head.ProblemsBelow, n.Problems...)
	}
	return &runstatus.Snapshot{Status: runstatus.Status{Nodes: append([]runstatus.Node{head}, nodes...)}, Held: map[string]bool{}}
}

func failing(name string) runstatus.Node {
	return runstatus.Node{Key: "automation:" + name, Name: name, Status: runstatus.NodeStatus{Health: runstatus.HealthError},
		Problems: []runstatus.Reason{{Text: name + " failed", Health: runstatus.HealthError, Node: "automation:" + name}}}
}

func holding(s *runstatus.Snapshot, key string) *runstatus.Snapshot {
	s.Held[key] = true
	return s
}

func TestWhatsToldIsTheDifferenceFromWhatWasTold(t *testing.T) {
	ok := runstatus.Node{Key: "automation:backup", Name: "backup", Status: runstatus.NodeStatus{Health: runstatus.HealthOK}}
	onlyPausedNeedIt := runstatus.Node{Key: "plugin:cal", Name: "cal", Status: runstatus.NodeStatus{Health: runstatus.HealthError},
		Problems: []runstatus.Reason{{Text: "the plugin cal can't be reached", Health: runstatus.HealthError, Node: "plugin:cal"}}}
	heard := holding(tree(failing("standup"), ok, failing("running"), failing("theirs")), "automation:running")
	heard.Nodes[4].Problems[0].Quiet = true
	heard.Nodes = append(heard.Nodes, onlyPausedNeedIt)
	toldOf := func(toldRed ...string) []string {
		var told []string
		for _, n := range Told(heard, toldRed) {
			told = append(told, fmt.Sprint(n.Title, " ", n.About, " ", n.Red))
		}
		return told
	}
	if told, want := toldOf("automation:backup"), []string{"standup failed automation:standup true", "backup recovered automation:backup false"}; !slices.Equal(told, want) {
		t.Fatalf("told %q, want %q", told, want)
	}
	if told := toldOf("automation:standup"); len(told) != 0 {
		t.Fatalf("told again what was told, or a recovery of what wasn't told red: %q", told)
	}
}

func TestAProblemIsToldOnceWhereItComesFrom(t *testing.T) {
	signedOut := runstatus.Node{Key: "sign-in:cal", Name: "cal", Status: runstatus.NodeStatus{Health: runstatus.HealthError},
		Problems: []runstatus.Reason{{Text: "cal isn't signed in", Health: runstatus.HealthError, Setup: true, Node: "sign-in:cal"}}}
	stopped := func(names ...string) []runstatus.Node {
		nodes := []runstatus.Node{signedOut}
		for _, name := range names {
			n := failing(name)
			n.Problems[0].From = signedOut.Key
			nodes = append(nodes, n)
		}
		return nodes
	}
	for _, c := range []struct {
		name          string
		heard         *runstatus.Snapshot
		toldRed, want []string
	}{
		{"it stops nothing yet", tree(stopped()...), nil, nil},
		{"it stops two", tree(stopped("agenda", "digest")...), nil, []string{"cal isn't signed in"}},
		{"what failed by itself, stopped since", tree(stopped("agenda")...), []string{"automation:agenda", signedOut.Key}, nil},
	} {
		var told []string
		for _, n := range Told(c.heard, c.toldRed) {
			told = append(told, n.Title)
		}
		if !slices.Equal(told, c.want) {
			t.Errorf("%s: told %q, want %q", c.name, told, c.want)
		}
	}
}

func TestEachChangeInAVerdictIsLogged(t *testing.T) {
	fine := runstatus.Node{Key: "automation:backup", Name: "backup", Status: runstatus.NodeStatus{Health: runstatus.HealthOK}}
	var logged []string
	var was *runstatus.Snapshot
	for _, is := range []*runstatus.Snapshot{tree(), tree(fine, failing("standup")), tree(fine, failing("standup")), holding(tree(fine), "automation:standup")} {
		logged = append(logged, Logged(was, is)...)
		was = is
	}
	if want := []string{"status: automation:standup new → error; appeared: standup failed"}; !slices.Equal(logged, want) {
		t.Fatalf("logged %q, want %q", logged, want)
	}
}
