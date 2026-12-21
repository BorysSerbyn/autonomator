package reporters

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func tree(nodes ...runstatus.Judged) *runstatus.Snapshot {
	head := runstatus.Judged{Node: runstatus.Node{Key: "core", Name: "autonomator", Status: runstatus.NodeStatus{Health: runstatus.HealthOK}}}
	for _, n := range nodes {
		head.ProblemsBelow = append(head.ProblemsBelow, n.Problems...)
	}
	return &runstatus.Snapshot{Nodes: append([]runstatus.Judged{head}, nodes...)}
}

func failing(held bool) runstatus.Judged {
	return runstatus.Judged{Node: runstatus.Node{Key: "automation:standup", Name: "standup", Status: runstatus.NodeStatus{Health: runstatus.HealthError},
		Problems: []runstatus.Reason{{Text: "standup failed", Health: runstatus.HealthError, Node: "automation:standup"}}}, Held: held, Notifies: true}
}

func TestWhatsToldIsTheDifferenceFromWhatWasTold(t *testing.T) {
	ok := runstatus.Judged{Node: runstatus.Node{Key: "automation:backup", Name: "backup", Status: runstatus.NodeStatus{Health: runstatus.HealthOK}}, Notifies: true}
	onlyPausedNeedIt := runstatus.Judged{Node: runstatus.Node{Key: "plugin:cal", Name: "cal", Status: runstatus.NodeStatus{Health: runstatus.HealthError},
		Problems: []runstatus.Reason{{Text: "the plugin cal can't be reached", Health: runstatus.HealthError, Node: "plugin:cal"}}}, Notifies: true}
	heard := tree(failing(false), ok, failing(true))
	heard.Nodes = append(heard.Nodes, onlyPausedNeedIt)
	toldOf := func(toldRed ...string) []string {
		var told []string
		for _, n := range Told(heard, toldRed) {
			told = append(told, n.Title+" ["+n.Problem+n.Recovered+"]")
		}
		return told
	}
	if told, want := toldOf("automation:backup"), []string{"standup failed [automation:standup]", "backup recovered [automation:backup]"}; !slices.Equal(told, want) {
		t.Fatalf("told %q, want %q", told, want)
	}
	if told := toldOf("automation:standup"); len(told) != 0 {
		t.Fatalf("told again what was told, or a recovery of what wasn't told red: %q", told)
	}
}

func TestEachChangeInAVerdictIsLogged(t *testing.T) {
	fine := runstatus.Judged{Node: runstatus.Node{Key: "automation:backup", Name: "backup", Status: runstatus.NodeStatus{Health: runstatus.HealthOK}}}
	var logged []string
	var was *runstatus.Snapshot
	for _, is := range []*runstatus.Snapshot{tree(), tree(fine, failing(false)), tree(fine, failing(false)), tree(fine, failing(true))} {
		logged = append(logged, Logged(was, is)...)
		was = is
	}
	if want := []string{"status: automation:standup new → error; appeared: standup failed"}; !slices.Equal(logged, want) {
		t.Fatalf("logged %q, want %q", logged, want)
	}
}

func TestAnUpdateIsToldOnceWhenTheStatusFirstHasIt(t *testing.T) {
	is := &runstatus.Snapshot{Updated: &runstatus.Updated{Tag: "v2.1.0", Automatic: true, Text: "Autonomator updated to 2.1.0"}}
	var told []string
	for _, was := range []*runstatus.Snapshot{nil, {}, is} {
		for _, n := range Updated(was, is) {
			told = append(told, n.Title+": "+n.Body)
		}
	}
	want := "Autonomator updated to 2.1.0: Installed automatically. Click to see what's new."
	if !slices.Equal(told, []string{want, want}) {
		t.Fatalf("told %q", told)
	}
}
