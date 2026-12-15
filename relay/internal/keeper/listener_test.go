package keeper_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type listening struct {
	*keeper.Keeper
	pushed chan push.Message
	stop   func()
}

func listen(t *testing.T, paths config.Paths, fake *fakeserve.Serve, change func(*keeper.Keeper)) *listening {
	t.Helper()
	remotes := map[string]config.Remote{"homelab": {Destination: "homelab", Command: "autono"}}
	l := &listening{pushed: make(chan push.Message, 300)}
	l.Keeper = keeper.New(paths, remotes, func(config.Remote) serve.Transport { return fake }, nil)
	l.FetchDelay, l.Backoff = time.Millisecond, time.Millisecond
	l.Notify = func(_ context.Context, m push.Message) bool { l.pushed <- m; return true }
	if change != nil {
		change(l.Keeper)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	l.stop = func() { cancel(); <-done }
	t.Cleanup(l.stop)
	return l
}

func (l *listening) connected(t *testing.T) *listening {
	t.Helper()
	eventually(t, "connected", func() bool { c, _ := l.Core("homelab"); return c.State == serve.Connected })
	return l
}

func (l *listening) next(t *testing.T) push.Message {
	t.Helper()
	select {
	case m := <-l.pushed:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("nothing pushed")
	}
	return push.Message{}
}

var t0 = time.Date(2026, 12, 13, 7, 0, 0, 0, time.UTC)

func system(id, title string) wire.Notification {
	return wire.Notification{ID: id, At: t0, Source: "system", Title: title, RunStatusTarget: wire.RunStatusTarget{Action: "show-run"}}
}

func TestEachNewSystemNotificationIsPushedOnce(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	fake.Notes = []wire.Notification{system("20261213T070000-aaaa", "Old news")}
	l := listen(t, paths, fake, nil).connected(t)

	failed := system("20261213T080000-bbbb", "timesheet failed")
	failed.Body, failed.Hook, failed.Run, failed.Urgent = "It exited 1", "timesheet", "timesheet/2026-12-13T080000", true
	fake.Notify(failed, wire.Notification{ID: "20261213T080001-cccc", Source: "run", Title: "A routine's own", RunStatusTarget: wire.RunStatusTarget{Action: "show-run"}})
	m := l.next(t)
	want := push.Message{ID: failed.ID, Core: "homelab", Title: "homelab: timesheet failed", Body: "It exited 1",
		Path: "/cores/homelab/runs/timesheet/2026-12-13T080000", Tags: []string{"homelab", "timesheet"}, Urgent: true}
	if m.ID != want.ID || m.Title != want.Title || m.Body != want.Body || m.Path != want.Path || !slices.Equal(m.Tags, want.Tags) || !m.Urgent {
		t.Fatalf("%+v", m)
	}

	changed := failed
	changed.Title = "timesheet failed (seen)"
	fake.Send(wire.Message{Type: "notification", Notification: &changed})
	fake.Notify(system("20261213T090000-dddd", "standup missed its run"))
	if m := l.next(t); m.ID != "20261213T090000-dddd" || m.Path != "/cores/homelab" {
		t.Fatalf("a changed one pushed again, or a run's pushed: %+v", m)
	}

	fake.Notify(system("20261213T085900-eeee", "written late, stamped earlier"))
	if m := l.next(t); m.ID != "20261213T085900-eeee" {
		t.Fatalf("an older-stamped one written later: %+v", m)
	}

	dials := fake.Dials()
	fake.Drop()
	eventually(t, "a reconnection", func() bool {
		c, _ := l.Core("homelab")
		return fake.Dials() > dials && c.State == serve.Connected
	})
	fake.Notify(system("20261213T100000-ffff", "after the reconnection"))
	if m := l.next(t); m.ID != "20261213T100000-ffff" {
		t.Fatalf("pushed again after reconnecting: %+v", m)
	}

	l.stop()
	l = listen(t, paths, fake, nil).connected(t)
	fake.Notify(system("20261213T100000-0000", "same second, another one"))
	if m := l.next(t); m.ID != "20261213T100000-0000" {
		t.Fatalf("after a restart: %+v", m)
	}
}

func TestNothingIsPushedOnTheFirstConnection(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	fake.Notes = []wire.Notification{system("20261213T070000-aaaa", "Old"), system("20261213T070500-bbbb", "Older news")}
	l := listen(t, paths, fake, nil).connected(t)
	fake.Notify(system("20261213T080000-cccc", "New"))
	if m := l.next(t); m.ID != "20261213T080000-cccc" {
		t.Fatalf("%+v", m)
	}
	l.stop()
	if err := keeper.Forget(paths, "homelab"); err != nil {
		t.Fatal(err)
	}
	l = listen(t, paths, fake, nil).connected(t)
	fake.Notify(system("20261213T090000-dddd", "Newer"))
	if m := l.next(t); m.ID != "20261213T090000-dddd" {
		t.Fatalf("a forgotten core starts again from its newest: %+v", m)
	}
}

func TestWhatWasMissedIsPushedNewestFirstThenCounted(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	fake.Notes = []wire.Notification{system("20261213T070000-aaaa", "Old")}
	l := listen(t, paths, fake, nil).connected(t)
	fake.Notify(system("20261213T070100-bbbb", "Seen"))
	l.next(t)
	l.stop()
	for i := range 213 {
		n := system(fmt.Sprintf("20261213T080000-%04d", i), fmt.Sprint("missed ", i))
		n.At = t0.Add(time.Duration(i) * time.Minute)
		fake.Notes = append(fake.Notes, n, wire.Notification{ID: fmt.Sprintf("run-%04d", i), Source: "run", Title: "a routine's"})
	}
	l = listen(t, paths, fake, nil).connected(t)
	fake.Send(wire.Message{Type: "ping"})
	var titles []string
	for range 11 {
		titles = append(titles, l.next(t).Title)
	}
	if titles[0] != "homelab: missed 212" || titles[9] != "homelab: missed 203" || titles[10] != "203 more notifications from homelab" {
		t.Fatalf("%q", titles)
	}
	fake.Notify(system("20261213T090000-zzzz", "live"))
	if m := l.next(t); m.ID != "20261213T090000-zzzz" {
		t.Fatalf("%+v", m)
	}
}

func TestUnreachableAfterTheGraceThenReconnected(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	timers := make(chan func(), 10)
	var graces []time.Duration
	l := listen(t, paths, fake, func(k *keeper.Keeper) {
		k.Later = func(d time.Duration, f func()) func() bool {
			graces = append(graces, d)
			timers <- f
			return func() bool { return true }
		}
	})
	timer := func() func() {
		t.Helper()
		select {
		case f := <-timers:
			return f
		case <-time.After(5 * time.Second):
			t.Fatal("no grace started")
		}
		return nil
	}
	state := func(want string) func() bool {
		return func() bool { c, _ := l.Core("homelab"); return c.State == want }
	}
	eventually(t, "connected", state(serve.Connected))

	fake.Set(func(s *fakeserve.Serve) { s.Unreachable = errors.New("connection refused") })
	fake.Drop()
	brief := timer()
	fake.Set(func(s *fakeserve.Serve) { s.Unreachable = nil })
	eventually(t, "back within the grace", state(serve.Connected))
	brief()

	fake.Set(func(s *fakeserve.Serve) { s.Unreachable = errors.New("connection refused") })
	fake.Drop()
	timer()()
	if m := l.next(t); m.Title != "homelab unreachable" || m.Path != "/cores/homelab" || m.Body != "The relay hasn't reached it for 2 minutes.\ncan't be reached: connection refused" {
		t.Fatalf("%+v", m)
	}
	if graces[0] != 2*time.Minute {
		t.Errorf("grace %v", graces)
	}

	l.stop()
	l = listen(t, paths, fake, nil)
	fake.Set(func(s *fakeserve.Serve) { s.Unreachable = nil })
	if m := l.next(t); m.Title != "homelab reconnected" {
		t.Fatalf("%+v", m)
	}
}

func TestEveryNewNotificationIsPushedEvenInABurst(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	l := listen(t, paths, fake, nil).connected(t)
	var burst []wire.Notification
	for i := range 70 {
		burst = append(burst, system(fmt.Sprintf("20261213T080000-%04d", i), "burst"))
	}
	fake.Notify(burst...)
	for i := range 70 {
		if m := l.next(t); m.ID != burst[i].ID {
			t.Fatalf("%d: %+v", i, m)
		}
	}
}

func TestAPushCutShortIsSentAfterARestart(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	sending := make(chan push.Message, 1)
	l := listen(t, paths, fake, func(k *keeper.Keeper) {
		k.Notify = func(ctx context.Context, m push.Message) bool {
			sending <- m
			<-ctx.Done()
			return false
		}
	}).connected(t)
	fake.Notify(system("20261213T080000-bbbb", "timesheet failed"))
	select {
	case <-sending:
	case <-time.After(5 * time.Second):
		t.Fatal("never sent")
	}
	l.stop()

	l = listen(t, paths, fake, nil).connected(t)
	if m := l.next(t); m.ID != "20261213T080000-bbbb" {
		t.Fatalf("%+v", m)
	}
	fake.Notify(system("20261213T090000-cccc", "next"))
	if m := l.next(t); m.ID != "20261213T090000-cccc" {
		t.Fatalf("pushed twice: %+v", m)
	}
}

func TestARelayFromBeforeTheStreamPushesNothingOld(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	if err := config.WriteFile(paths.Notified("homelab"), []byte(`{"started":true,"seen":["20261213T070000-aaaa"],"count":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := fakeserve.New()
	for i := range 12 {
		fake.Notes = append(fake.Notes, system(fmt.Sprintf("20261213T080000-%04d", i), "old"))
	}
	l := listen(t, paths, fake, nil).connected(t)
	fake.Notify(system("20261213T090000-zzzz", "new"))
	if m := l.next(t); m.ID != "20261213T090000-zzzz" {
		t.Fatalf("pushed what came before it followed the stream: %+v", m)
	}
}

func TestAReplayAfterTheSessionMovedOnIsOnlySeen(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	l := listen(t, paths, fake, nil).connected(t)
	fake.Notify(system("20261213T080000-aaaa", "first"))
	l.next(t)
	late := system("20261213T070000-bbbb", "replayed late")
	fake.Send(wire.Message{Type: "notification", Notification: &late, Replayed: true})
	changed := late
	changed.Title = "replayed late, changed"
	fake.Send(wire.Message{Type: "notification", Notification: &changed})
	fake.Notify(system("20261213T090000-cccc", "next"))
	if m := l.next(t); m.ID != "20261213T090000-cccc" {
		t.Fatalf("pushed one an older core replayed late: %+v", m)
	}
}

func TestAnOlderCoresMissedArePushedThoughAPingCameFirst(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	fake.Legacy = true
	fake.Notes = []wire.Notification{system("20261213T070000-aaaa", "Old")}
	l := listen(t, paths, fake, nil).connected(t)
	fake.Notify(system("20261213T070100-bbbb", "Seen"))
	if m := l.next(t); m.ID != "20261213T070100-bbbb" {
		t.Fatalf("%+v", m)
	}
	l.stop()
	missed := system("20261213T080000-cccc", "missed")
	missed.At = t0.Add(time.Hour)
	fake.Notes = append(fake.Notes, missed)
	gate := make(chan struct{})
	fake.WindowGate = gate
	l = listen(t, paths, fake, nil).connected(t)
	fake.Send(wire.Message{Type: "ping"})
	close(gate)
	if m := l.next(t); m.ID != missed.ID {
		t.Fatalf("what it missed wasn't pushed: %+v", m)
	}
}
