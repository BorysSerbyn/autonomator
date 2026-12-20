package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAWalkReadsWhatItAsksOnceAndForgetsItAfter(t *testing.T) {
	a := testApp(t)
	reads := 0
	read := func() (int, error) { reads++; return reads, nil }
	if got := ok(once(a, "x", read))(t); got != 1 || ok(once(a, "x", read))(t) != 2 {
		t.Fatalf("outside a walk, each ask reads: %d, %d", got, reads)
	}
	done := a.startWalk()
	if got := ok(once(a, "x", read))(t); got != 3 || ok(once(a, "x", read))(t) != 3 {
		t.Fatalf("a walk read twice: %d reads", reads)
	}
	done()
	if got := ok(once(a, "x", read))(t); got != 4 {
		t.Fatalf("after the walk, it kept what it read: %d", got)
	}
}

func TestAnAutomationsFileIsReadOncePerWalk(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "brief", "schedule: \"0 9 * * *\"\n")
	g := loaded(a)
	n := installed[*automation](g)[0]
	if first := n.def(); first == n.def() {
		t.Fatal("outside a walk, an automation's file is read once for two asks")
	}
	done := a.startWalk()
	defer done()
	if first := n.def(); first != n.def() {
		t.Fatal("a walk read an automation's file twice")
	}
}

func TestOneJudgementGivesTheWholeStatusInEveryDetail(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "brief", "schedule: \"0 9 * * *\"\n")
	g := loaded(a)
	j := newJudging(g, nil)
	problems := ok(j.judge())(t)
	all := ok(j.view(StatusQuery{Detail: runstatus.DetailAll}, problems))(t)
	fresh := ok(g.status(time.Now(), StatusQuery{Detail: runstatus.DetailAll}))(t)
	if len(all.Nodes) == 0 || len(all.Nodes) != len(fresh.Nodes) || all.ValidUntil != nil {
		t.Fatalf("the judged status in all detail: %d nodes, valid until %v; asked afresh, %d nodes", len(all.Nodes), all.ValidUntil, len(fresh.Nodes))
	}
	if problems.Nodes != nil || len(problems.Entries) != len(all.Entries) || problems.ValidUntil == nil {
		t.Fatalf("the judged status's problems: %+v", problems)
	}
}
