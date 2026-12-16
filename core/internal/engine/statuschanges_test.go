package engine

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func TestAStatusChangeIsToldAndLoggedOnce(t *testing.T) {
	a := testApp(t)
	look := func(st streamState) (titles, logged []string) {
		t.Helper()
		cal := &streamObject{def: Stream{"cal"}}
		cal.state.Store(&st)
		top := &appNode{below: []Node{cal, cal}}
		top.state.Store(&coreState{automations: 2})
		logged = stderrLines(t, func() {
			if err := a.noteChanges(top, &runstatus.Status{}, time.Now()); err != nil {
				t.Fatal(err)
			}
		})
		f, _ := notifications.Load(a.Layout.Notifications())
		for _, n := range f.Notifications {
			titles = append(titles, n.Title)
		}
		return titles, logged
	}
	failing := streamState{failing: said.T("boom")}
	if titles, lines := look(failing); len(titles) != 0 || len(lines) != 0 {
		t.Fatalf("the first look told %v and logged %v", titles, lines)
	}
	if titles, lines := look(streamState{}); len(titles) != 0 || len(lines) != 1 ||
		!strings.HasSuffix(lines[0], "status: stream:cal error → ok; cleared: the stream cal is failing: boom") {
		t.Fatalf("well again, never told: %v, %v", titles, lines)
	}
	if titles, lines := look(failing); len(titles) != 1 || titles[0] != "the stream cal is failing: boom" || len(lines) != 1 {
		t.Fatalf("turning red, used twice: %v, %v", titles, lines)
	}
	if titles, lines := look(streamState{paused: true}); len(titles) != 1 || len(lines) != 0 {
		t.Fatalf("paused, it keeps its status: %v, %v", titles, lines)
	}
	if titles, _ := look(streamState{}); len(titles) != 2 || titles[1] != "cal recovered" {
		t.Fatalf("recovering: %v", titles)
	}
}

func stderrLines(t *testing.T, during func()) []string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	during()
	os.Stderr = was
	_ = w.Close()
	out, _ := io.ReadAll(r)
	if len(out) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}
