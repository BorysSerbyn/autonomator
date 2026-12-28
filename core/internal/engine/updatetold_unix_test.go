//go:build unix

package engine

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestAnUpdateIsToldOnceWhenItHasFinished(t *testing.T) {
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
	told := func(p update.Progress) (titles []string) {
		t.Helper()
		recorded(p)
		readUpdateNow(t, a)
		for _, n := range notificationsOf(t, a) {
			titles = append(titles, n.Title+": "+n.Body)
		}
		return titles
	}
	started := time.Now().Add(-10 * time.Second)
	finished, longAgo := started.Add(5*time.Second), started.Add(-a.notificationRetention())
	installing := update.Progress{Tag: "v2.1.0", StartedAt: started, Detached: true, Automatic: true}
	for _, c := range []struct {
		what     string
		progress update.Progress
	}{
		{"one installed in a terminal", update.Progress{Tag: "v2.1.0", StartedAt: started, FinishedAt: &finished}},
		{"one to another version", update.Progress{Tag: "v2.0.0", StartedAt: started, FinishedAt: &finished, Detached: true}},
		{"one whose notification may be gone", update.Progress{Tag: "v2.1.0", StartedAt: longAgo, FinishedAt: &longAgo, Detached: true}},
		{"one still installing", installing},
		{"one that failed after this version started", update.Progress{Tag: "v2.1.0", StartedAt: started, FinishedAt: &finished, Detached: true, Error: "no disk"}},
	} {
		if titles := told(c.progress); len(titles) != 0 {
			t.Fatalf("%s: told %q", c.what, titles)
		}
	}
	done := installing
	done.FinishedAt = &finished
	want := []string{product.Name + " updated to 2.1.0: Installed automatically."}
	if titles := told(done); !slices.Equal(titles, want) {
		t.Fatalf("finished: told %q", titles)
	}
	restarted(a)
	if titles := told(done); !slices.Equal(titles, want) {
		t.Fatalf("read again after a restart: told %q", titles)
	}
	product.Version = "2.2.0"
	next := update.Progress{Tag: "v2.2.0", StartedAt: started, Detached: true}
	recorded(next)
	startDaemon(t, a, "notes")
	if ns := notificationsOf(t, a); len(ns) != 1 {
		t.Fatalf("told before it finished: %+v", ns)
	}
	next.FinishedAt = &finished
	recorded(next)
	waitUntil(t, "the daemon it started tells of it", func() bool {
		ns := notificationsOf(t, a)
		return len(ns) == 2 && ns[1].Title == product.Name+" updated to 2.2.0" && ns[1].Action == "show-updates"
	})
}

func TestAnInstallTheUpdaterDidntMakeIsTold(t *testing.T) {
	version := product.Version
	t.Cleanup(func() { product.Version = version })
	product.Version = "2.1.0"
	a := testApp(t)
	writePrompt(t, a, "notes", "autonomator.schedule: \"0 9 * * *\"\n")
	own := ownOf(a)
	installed := func(over string) update.Progress {
		t.Helper()
		if err := own.RecordUpdate(over); err != nil {
			t.Fatal(err)
		}
		p, _, err := update.ReadProgress(a.Layout.UpdateProgress())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := installed("2.1.0"); p.Tag != "" {
		t.Fatalf("the same version again: recorded %+v", p)
	}
	unlock, err := filelock.Lock(a.Layout.UpdateLock(), false)
	if err != nil {
		t.Fatal(err)
	}
	if p := installed("2.0.0"); p.Tag != "" {
		t.Fatalf("while the updater, which records its own, is installing: recorded %+v", p)
	}
	unlock()
	if p := installed("2.0.0"); p.Tag != "v2.1.0" {
		t.Fatalf("recorded %+v", p)
	}
	startDaemon(t, a, "notes")
	waitUntil(t, "the daemon it started tells of it", func() bool {
		ns := notificationsOf(t, a)
		return len(ns) == 1 && ns[0].Title == product.Name+" updated to 2.1.0" && ns[0].Action == "show-updates"
	})
}

type answersOnce struct {
	inProcess
	conn io.Closer
}

func (d *answersOnce) Dial() (io.ReadWriteCloser, error) {
	if d.conn != nil {
		return nil, errors.New("it isn't running")
	}
	conn, err := d.inProcess.Dial()
	d.conn = conn
	return conn, err
}

func TestADaemonThatDoesntComeBackFromAnUpdateIsSaid(t *testing.T) {
	was := backAfterAnUpdate
	t.Cleanup(func() { backAfterAnUpdate = was })
	backAfterAnUpdate = 50 * time.Millisecond
	a := testApp(t)
	now := time.Now()
	worked(t, atomicfile.WriteJSON(a.Layout.UpdateProgress(), update.Progress{Tag: "v2.0.0", StartedAt: now, UpdatedAt: now}))
	readUpdateNow(t, a)
	daemon := &answersOnce{inProcess: inProcess{&daemon{live: a.graph}}}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	var said []error
	(&Client{daemon: daemon}).WatchUpdateStatus(ctx, func(is UpdateFacts, none error) {
		if said = append(said, none); none != nil {
			stop()
		} else if is.Progress.State == update.StateInstalling {
			_ = daemon.conn.Close()
		}
	})
	if len(said) != 2 || said[0] != nil || !errors.Is(said[1], errDaemonDown) {
		t.Fatalf("it said %v", said)
	}
}
