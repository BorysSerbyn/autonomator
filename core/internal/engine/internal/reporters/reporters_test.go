package reporters

import (
	"fmt"
	"slices"
	"testing"
	"time"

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
		var kept []Notice
		for _, key := range toldRed {
			kept = append(kept, Notice{About: key, Red: true})
		}
		for _, n := range Told(heard, Memory{Notices: kept}) {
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

func TestAStopIsToldOnlyOnceWhatStoppedItIsKnownAndWhileItsNews(t *testing.T) {
	now := time.Now()
	agenda := failing("agenda")
	agenda.Target.Hook, agenda.Problems[0].StoppedBy = "agenda", "backend"
	backend := runstatus.Node{Key: "backend", Name: "backend", Status: runstatus.NodeStatus{Health: runstatus.HealthOK}}
	heard := tree(agenda, backend)
	stopped := func(ago time.Duration) {
		ended := now.Add(-ago)
		heard.Rows = []runstatus.Entry{{Shown: runstatus.Shown{Section: "routines"}, Name: "agenda", Ran: runstatus.Ran{LastRun: &runstatus.Run{FinishedAt: &ended, StoppedBy: "backend"}}}}
	}
	told := func(notices ...Notice) int {
		return len(Told(heard, Memory{Notices: notices, Since: now.Add(-time.Hour)}))
	}
	recovered := func(ago time.Duration) Notice { return Notice{About: "backend", Heard: now.Add(-ago)} }
	stopped(time.Minute)
	if n := told(); n != 1 {
		t.Fatalf("told %d", n)
	}
	if before, after := told(recovered(2*time.Minute)), told(recovered(0)); before != 1 || after != 0 {
		t.Fatalf("told %d after a recovery from before it, and %d after one that followed it", before, after)
	}
	holding(heard, "backend")
	if n := told(); n != 0 {
		t.Fatalf("told %d while what stopped it is being read", n)
	}
	delete(heard.Held, "backend")
	stopped(2 * time.Hour)
	if n := told(); n != 0 {
		t.Fatalf("told %d of a stop older than what's remembered", n)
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
