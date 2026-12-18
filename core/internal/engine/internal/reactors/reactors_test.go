package reactors

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type heardOutside struct {
	told   []string
	logged []string
}

func (o *heardOutside) Notify(n notifications.Notification) bool {
	o.told = append(o.told, n.Title)
	return true
}

func (o *heardOutside) Log(line string) { o.logged = append(o.logged, line) }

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

func TestATurnToRedIsToldOnceAndItsRecoveryOnce(t *testing.T) {
	ok := runstatus.Node{Key: "automation:standup", Name: "standup", Health: runstatus.HealthOK, Notifies: true}
	remote := runstatus.Node{Key: "remote:pi", Name: "pi", Health: runstatus.HealthError,
		Problems: []runstatus.Reason{{Text: "backup failed", Health: runstatus.HealthError, Target: runstatus.Target{Remote: "pi"}}}}
	out := &heardOutside{}
	var m Memory
	for _, heard := range []*runstatus.Status{tree(failing(false)), tree(ok), tree(failing(false), remote), tree(failing(false)),
		tree(failing(true)), tree(ok)} {
		m = Notifying(m, heard, out)
	}
	if want := []string{"standup failed", "standup recovered"}; !slices.Equal(out.told, want) {
		t.Fatalf("told %q, want %q", out.told, want)
	}
}

func TestARedTheStatusDoesntShowIsNeitherToldNorForgotten(t *testing.T) {
	plugin := runstatus.Node{Key: "plugin:cal", Name: "cal", Health: runstatus.HealthError, Notifies: true,
		Problems: []runstatus.Reason{{Text: "the plugin cal can't be reached", Health: runstatus.HealthError}}}
	onlyPausedNeedIt := &runstatus.Status{Nodes: []runstatus.Node{plugin}}
	out := &heardOutside{}
	m := Memory{}
	for _, heard := range []*runstatus.Status{onlyPausedNeedIt, tree(plugin), onlyPausedNeedIt, tree(plugin)} {
		m = Notifying(m, heard, out)
	}
	if !slices.Equal(out.told, []string{"the plugin cal can't be reached"}) {
		t.Fatalf("told %q", out.told)
	}
}

func TestEachChangeInAVerdictIsLoggedOnce(t *testing.T) {
	out := &heardOutside{}
	var m Memory
	core := runstatus.Node{Key: "core", Name: "autonomator", Health: runstatus.HealthOK}
	fine := runstatus.Node{Key: "automation:backup", Name: "backup", Health: runstatus.HealthOK}
	for _, heard := range []*runstatus.Status{tree(core), tree(), tree(core, fine, failing(false)), tree(core, fine, failing(false)), tree(core, fine, failing(true))} {
		m = Logging(m, heard, out)
	}
	if want := []string{"status: automation:standup new → error; appeared: standup failed"}; !slices.Equal(out.logged, want) {
		t.Fatalf("logged %q, want %q", out.logged, want)
	}
}
