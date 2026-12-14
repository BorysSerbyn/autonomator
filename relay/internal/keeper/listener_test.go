package keeper_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type listening struct {
	*keeper.Keeper
	pushed chan push.Message
	stop   func()
}

func listen(t *testing.T, paths config.Paths, serve *fakeserve.Serve, change func(*keeper.Keeper)) *listening {
	t.Helper()
	remotes := map[string]config.Remote{"homelab": {Destination: "homelab", Command: "autono"}}
	l := &listening{pushed: make(chan push.Message, 200)}
	l.Keeper = keeper.New(paths, remotes, func(config.Remote) session.Transport { return serve }, nil)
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

func windowsAsked(serve *fakeserve.Serve) int {
	n := 0
	for _, r := range serve.Asked() {
		if r.Command == wire.WindowCommand {
			n++
		}
	}
	return n
}

func system(id, title string) wire.Notification {
	return wire.Notification{ID: id, Source: "system", Title: title, Action: "show-run"}
}

func TestEachNewSystemNotificationIsPushedOnce(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	serve := fakeserve.New()
	serve.Window = wire.Window{Notifications: []wire.Notification{system("20261213T070000-aaaa", "Old news")}, Count: 1}
	l := listen(t, paths, serve, nil)
	eventually(t, "the first window", func() bool { return windowsAsked(serve) == 1 })

	failed := system("20261213T080000-bbbb", "timesheet failed")
	failed.Body, failed.Hook, failed.Run, failed.Urgent = "It exited 1", "timesheet", "timesheet/2026-12-13T080000", true
	serve.Notify(failed, wire.Notification{ID: "20261213T080001-cccc", Source: "run", Title: "A routine's own", Action: "show-run"})
	m := l.next(t)
	want := push.Message{ID: failed.ID, Core: "homelab", Title: "homelab: timesheet failed", Body: "It exited 1",
		Path: "/cores/homelab/runs/timesheet/2026-12-13T080000", Tags: []string{"homelab", "timesheet"}, Urgent: true}
	if m.ID != want.ID || m.Title != want.Title || m.Body != want.Body || m.Path != want.Path || !slices.Equal(m.Tags, want.Tags) || !m.Urgent {
		t.Fatalf("%+v", m)
	}

	serve.Send(wire.Message{Type: "notification"})
	serve.Notify(system("20261213T090000-dddd", "standup missed its run"))
	if m := l.next(t); m.ID != "20261213T090000-dddd" || m.Path != "/cores/homelab" {
		t.Fatalf("pushed again, or not the new one: %+v", m)
	}

	serve.Notify(system("20261213T085900-eeee", "written late, stamped earlier"))
	if m := l.next(t); m.ID != "20261213T085900-eeee" {
		t.Fatalf("an older-stamped one written later: %+v", m)
	}

	asked := windowsAsked(serve)
	serve.Drop()
	eventually(t, "a reconnection", func() bool { return serve.Dials() >= 2 && windowsAsked(serve) > asked })
	serve.Notify(system("20261213T100000-ffff", "after the reconnection"))
	if m := l.next(t); m.ID != "20261213T100000-ffff" {
		t.Fatalf("pushed again after reconnecting: %+v", m)
	}

	l.stop()
	l = listen(t, paths, serve, nil)
	serve.Notify(system("20261213T100000-0000", "same second, another one"))
	if m := l.next(t); m.ID != "20261213T100000-0000" {
		t.Fatalf("after a restart: %+v", m)
	}
}

func TestNothingIsPushedOnTheFirstConnection(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	serve := fakeserve.New()
	serve.Window = wire.Window{Notifications: []wire.Notification{system("20261213T070000-aaaa", "Old"), system("20261213T070500-bbbb", "Older news")}, Count: 2}
	l := listen(t, paths, serve, nil)
	eventually(t, "the first window", func() bool { return windowsAsked(serve) == 1 })
	serve.Notify(system("20261213T080000-cccc", "New"))
	if m := l.next(t); m.ID != "20261213T080000-cccc" {
		t.Fatalf("%+v", m)
	}
	l.stop()
	if err := keeper.Forget(paths, "homelab"); err != nil {
		t.Fatal(err)
	}
	l = listen(t, paths, serve, nil)
	eventually(t, "the window again", func() bool { return windowsAsked(serve) == 3 })
	serve.Notify(system("20261213T090000-dddd", "Newer"))
	if m := l.next(t); m.ID != "20261213T090000-dddd" {
		t.Fatalf("a forgotten core starts again from its newest: %+v", m)
	}
}

func TestUnreachableAfterTheGraceThenReconnected(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	serve := fakeserve.New()
	timers := make(chan func(), 10)
	var graces []time.Duration
	l := listen(t, paths, serve, func(k *keeper.Keeper) {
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
	eventually(t, "connected", state(session.Connected))

	serve.Set(func(s *fakeserve.Serve) { s.Unreachable = errors.New("connection refused") })
	serve.Drop()
	brief := timer()
	serve.Set(func(s *fakeserve.Serve) { s.Unreachable = nil })
	eventually(t, "back within the grace", state(session.Connected))
	brief()

	serve.Set(func(s *fakeserve.Serve) { s.Unreachable = errors.New("connection refused") })
	serve.Drop()
	timer()()
	if m := l.next(t); m.Title != "homelab unreachable" || m.Path != "/cores/homelab" || m.Body != "The relay hasn't reached it for 2 minutes.\ncan't be reached: connection refused" {
		t.Fatalf("%+v", m)
	}
	if graces[0] != 2*time.Minute {
		t.Errorf("grace %v", graces)
	}

	l.stop()
	l = listen(t, paths, serve, nil)
	serve.Set(func(s *fakeserve.Serve) { s.Unreachable = nil })
	if m := l.next(t); m.Title != "homelab reconnected" {
		t.Fatalf("%+v", m)
	}
}

func TestNotificationsTheWindowMissedAreCounted(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	serve := fakeserve.New()
	serve.Window = wire.Window{Notifications: []wire.Notification{system("20261213T070000-aaaa", "Old")}, Count: 1}
	l := listen(t, paths, serve, nil)
	eventually(t, "the first window", func() bool { return windowsAsked(serve) == 1 })

	serve.Set(func(s *fakeserve.Serve) {
		s.Window = wire.Window{Notifications: []wire.Notification{system("20261213T080000-bbbb", "B"), system("20261213T080100-cccc", "C")}, Count: 6}
	})
	serve.Send(wire.Message{Type: "notification"})
	var titles []string
	for range 3 {
		titles = append(titles, l.next(t).Title)
	}
	if strings.Join(titles, " | ") != "homelab: B | homelab: C | 3 more notifications from homelab" {
		t.Fatalf("%q", titles)
	}
}

func TestEveryNewNotificationIsPushedEvenInABurst(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	serve := fakeserve.New()
	l := listen(t, paths, serve, nil)
	eventually(t, "the first window", func() bool { return windowsAsked(serve) == 1 })
	var burst []wire.Notification
	for i := range 70 {
		burst = append(burst, system(fmt.Sprintf("20261213T080000-%04d", i), "burst"))
	}
	serve.Notify(burst...)
	for i := range 70 {
		if m := l.next(t); m.ID != burst[i].ID {
			t.Fatalf("%d: %+v", i, m)
		}
	}
}

func TestAPushCutShortIsSentAfterARestart(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	serve := fakeserve.New()
	sending := make(chan push.Message, 1)
	l := listen(t, paths, serve, func(k *keeper.Keeper) {
		k.Notify = func(ctx context.Context, m push.Message) bool {
			sending <- m
			<-ctx.Done()
			return false
		}
	})
	eventually(t, "the first window", func() bool { return windowsAsked(serve) == 1 })
	serve.Notify(system("20261213T080000-bbbb", "timesheet failed"))
	select {
	case <-sending:
	case <-time.After(5 * time.Second):
		t.Fatal("never sent")
	}
	l.stop()

	l = listen(t, paths, serve, nil)
	if m := l.next(t); m.ID != "20261213T080000-bbbb" {
		t.Fatalf("%+v", m)
	}
	serve.Notify(system("20261213T090000-cccc", "next"))
	if m := l.next(t); m.ID != "20261213T090000-cccc" {
		t.Fatalf("pushed twice: %+v", m)
	}
}
