package reporters

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func tree(nodes ...runstatus.Node) *runstatus.Status {
	s := &runstatus.Status{Nodes: nodes}
	for _, n := range nodes {
		s.Reasons = append(s.Reasons, n.Problems...)
	}
	return s
}

func failing(held bool) runstatus.Node {
	return runstatus.Node{Key: "automation:standup", Name: "standup", Health: runstatus.HealthError, Held: held, Notifies: true,
		Problems: []runstatus.Reason{{Text: "standup failed", Health: runstatus.HealthError}}}
}

func TestWhatsToldIsTheDifferenceFromWhatWasTold(t *testing.T) {
	ok := runstatus.Node{Key: "automation:backup", Name: "backup", Health: runstatus.HealthOK, Notifies: true}
	plugin := runstatus.Node{Key: "plugin:cal", Name: "cal", Health: runstatus.HealthError, Notifies: true,
		Problems: []runstatus.Reason{{Text: "the plugin cal can't be reached", Health: runstatus.HealthError}}}
	onlyPausedNeedIt := &runstatus.Status{Nodes: []runstatus.Node{plugin}}
	heard := tree(failing(false), ok, failing(true))
	heard.Nodes = append(heard.Nodes, onlyPausedNeedIt.Nodes...)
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
	core := runstatus.Node{Key: "core", Name: "autonomator", Health: runstatus.HealthOK}
	fine := runstatus.Node{Key: "automation:backup", Name: "backup", Health: runstatus.HealthOK}
	var logged []string
	var was *runstatus.Status
	for _, is := range []*runstatus.Status{tree(core), tree(core, fine, failing(false)), tree(core, fine, failing(false)), tree(core, fine, failing(true))} {
		logged = append(logged, Logged(was, is)...)
		was = is
	}
	if want := []string{"status: automation:standup new → error; appeared: standup failed"}; !slices.Equal(logged, want) {
		t.Fatalf("logged %q, want %q", logged, want)
	}
}

func TestAnUpdateIsToldOnceWhenTheStatusFirstHasIt(t *testing.T) {
	is := &runstatus.Status{Updated: &runstatus.Updated{Tag: "v2.1.0", Automatic: true, Text: "Autonomator updated to 2.1.0"}}
	var told []string
	for _, was := range []*runstatus.Status{nil, {}, is} {
		for _, n := range Updated(was, is) {
			told = append(told, n.Title+": "+n.Body)
		}
	}
	want := "Autonomator updated to 2.1.0: Installed automatically. Click to see what's new."
	if !slices.Equal(told, []string{want, want}) {
		t.Fatalf("told %q", told)
	}
}
