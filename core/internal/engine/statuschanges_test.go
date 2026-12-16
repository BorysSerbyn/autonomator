package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func TestAStatusChangeIsToldAndLoggedOnce(t *testing.T) {
	a := testApp(t)
	look := func(st streamState) (titles, unlogged []string) {
		t.Helper()
		cal := &dependencyNode{row: row{Dependency: Stream{"cal"}}, st: st}
		top := &appNode{alive: true, automations: 2, below: []Node{cal, cal}}
		if err := a.noteChanges(top, &runstatus.Status{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		f, _ := notifications.Load(a.Layout.Notifications())
		for _, n := range f.Notifications {
			titles = append(titles, n.Title)
		}
		s, _ := readStatuses(a.Layout.Statuses())
		return titles, s.Unlogged
	}
	failing := streamState{name: "cal", failing: said.T("boom")}
	if titles, lines := look(failing); len(titles) != 0 || len(lines) != 0 {
		t.Fatalf("the first look told %v and logged %v", titles, lines)
	}
	if titles, lines := look(streamState{name: "cal"}); len(titles) != 0 || len(lines) != 1 ||
		!strings.HasSuffix(lines[0], "status: stream:cal error → ok; cleared: the stream cal is failing: boom") {
		t.Fatalf("well again, never told: %v, %v", titles, lines)
	}
	if titles, lines := look(failing); len(titles) != 1 || titles[0] != "the stream cal is failing: boom" || len(lines) != 2 {
		t.Fatalf("turning red, used twice: %v, %v", titles, lines)
	}
	if titles, lines := look(streamState{name: "cal", paused: true}); len(titles) != 1 || len(lines) != 2 {
		t.Fatalf("paused, it keeps its status: %v, %v", titles, lines)
	}
	if titles, _ := look(streamState{name: "cal"}); len(titles) != 2 || titles[1] != "cal recovered" {
		t.Fatalf("recovering: %v", titles)
	}
	a.logStatusChanges()
	if s, _ := readStatuses(a.Layout.Statuses()); len(s.Unlogged) != 0 {
		t.Fatalf("still unlogged: %v", s.Unlogged)
	}
}
