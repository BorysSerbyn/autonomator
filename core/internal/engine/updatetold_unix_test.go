//go:build unix

package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestTheDaemonAnUpdateStartedTellsOfItOnce(t *testing.T) {
	version := product.Version
	t.Cleanup(func() { product.Version = version })
	product.Version = "2.1.0"
	a := testApp(t)
	writePrompt(t, a, "notes", "autonomator.schedule: \"0 9 * * *\"\n")
	recorded := func(p update.Progress) {
		t.Helper()
		p.UpdatedAt = p.StartedAt
		if err := atomicfile.WriteJSON(a.Layout.UpdateProgress(), p); err != nil {
			t.Fatal(err)
		}
	}
	toldAtStart := func(p update.Progress) (titles []string) {
		t.Helper()
		recorded(p)
		restarted(a)
		if err := a.graph.tellOfItsUpdate(time.Now()); err != nil {
			t.Fatal(err)
		}
		for _, n := range notificationsOf(t, a) {
			titles = append(titles, n.Title+": "+n.Body)
		}
		return titles
	}
	started := time.Now().Add(-10 * time.Second)
	finished, longAgo := started.Add(5*time.Second), started.Add(-a.notificationRetention())
	for what, p := range map[string]update.Progress{
		"one installed in a terminal":         {Tag: "v2.1.0", StartedAt: started, FinishedAt: &finished},
		"one that failed":                     {Tag: "v2.1.0", StartedAt: started, FinishedAt: &finished, Detached: true, Error: "no disk"},
		"one to another version":              {Tag: "v2.0.0", StartedAt: started, FinishedAt: &finished, Detached: true},
		"one whose notification may be gone":  {Tag: "v2.1.0", StartedAt: longAgo, FinishedAt: &longAgo, Detached: true},
		"one that stopped before it finished": {Tag: "v2.1.0", StartedAt: started.Add(-time.Hour), Detached: true},
	} {
		if told := toldAtStart(p); len(told) != 0 {
			t.Fatalf("%s: told %q", what, told)
		}
	}
	installing := update.Progress{Tag: "v2.1.0", StartedAt: started, Detached: true, Automatic: true}
	want := []string{product.Name + " updated to 2.1.0: Installed automatically. Click to see what's new."}
	if told := toldAtStart(installing); !slices.Equal(told, want) {
		t.Fatalf("still installing as this version started: told %q", told)
	}
	installing.FinishedAt = &finished
	if told := toldAtStart(installing); !slices.Equal(told, want) {
		t.Fatalf("started again: told %q", told)
	}
	product.Version = "2.2.0"
	recorded(update.Progress{Tag: "v2.2.0", StartedAt: started, FinishedAt: &finished, Detached: true})
	startDaemon(t, a, "notes")
	if ns := notificationsOf(t, a); len(ns) != 2 || ns[1].Title != product.Name+" updated to 2.2.0" || ns[1].Action != "show-updates" {
		t.Fatalf("told by the daemon: %+v", ns)
	}
}
