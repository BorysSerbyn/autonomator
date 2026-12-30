package views

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestTheRemotesInALineSayWhatsWrongAmongThem(t *testing.T) {
	waits := runstatus.Reason{Text: "nas: a notification waits for you", Health: runstatus.HealthAttention}
	down := runstatus.Reason{Text: "can't reach attic (since 12:03): timed out", Health: runstatus.HealthError}
	remote := func(whys ...runstatus.Reason) runstatus.Remote {
		return runstatus.Remote{State: runstatus.RemoteConnected, Problems: whys}
	}
	for _, c := range []struct {
		remotes                []runstatus.Remote
		count, health, summary string
	}{
		{nil, "None", "", ""},
		{[]runstatus.Remote{remote()}, "1 remote", "", ""},
		{[]runstatus.Remote{remote(), remote(waits)}, "2 remotes", "attention", waits.Text},
		{[]runstatus.Remote{remote(waits, down)}, "1 remote", "error", down.Text},
		{[]runstatus.Remote{remote(down), remote(), remote(waits)}, "3 remotes", "error", "2 have problems"},
	} {
		if is := Remotes(c.remotes, time.Now()); is.Remotes == nil || is.Count != c.count || string(is.Health) != c.health || is.Summary != c.summary {
			t.Errorf("%d remotes: %+v", len(c.remotes), is)
		}
	}
}
