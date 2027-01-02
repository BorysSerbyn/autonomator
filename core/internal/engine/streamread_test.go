package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestAStreamThatFailsShowsOnWhatHoldsItAndIsntTold(t *testing.T) {
	for stream, on := range map[string]string{
		string(watchingMyFiles): "data folder", string(watchingTheUpdate): "installed app", string(followingRequests): "permissions", string(watchingForWakes): "stream:the clock",
		appevents.Stream.Name: "stream:app-events",
	} {
		a := testApp(t)
		failed := &streamReading{Name: stream, Read: streams.Read{At: time.Now(), Failed: said.T("no space left")}}
		if err := a.graph.writer.apply(failed); err != nil {
			t.Fatal(err)
		}
		s := judgedStatus(t, a, time.Now())
		if got := s.Reaching(); len(got) != 1 || got[0].Node != on || got[0].Health != runstatus.HealthError || !strings.HasSuffix(got[0].Text, ": no space left") {
			t.Errorf("%s failing: %+v", stream, got)
		}
		if told := reporters.Told(s, reporters.Memory{}); len(told) != 0 {
			t.Errorf("%s failing is told: %+v", stream, told)
		}
	}
}

func TestAnEditToAFileOfMineLeavesWhatTheAppsOwnStreamsAreFailingOf(t *testing.T) {
	a := testApp(t)
	failed := &streamReading{Name: string(watchingForWakes), Read: streams.Read{At: time.Now(), Failed: said.T("it stopped")}}
	if err := a.graph.writer.apply(failed); err != nil {
		t.Fatal(err)
	}
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\n")
	if err := a.graph.settle(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := failureOf(a, string(watchingForWakes)); got == nil || got.Error != "it stopped" {
		t.Fatalf("after the edit it fails of %+v", got)
	}
}
