//go:build unix

package engine

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func snapshot(t *testing.T, a *App) (*notifications.File, bool) {
	t.Helper()
	n := a.graph.remoteNode("homelab")
	if n == nil {
		return &notifications.File{}, false
	}
	f := &n.state.Load().notes
	return f, len(f.Notifications) > 0
}

func ids(list []notifications.Standing) string {
	out := make([]string, len(list))
	for i, n := range list {
		out[i] = n.ID
	}
	return strings.Join(out, " ")
}

func listed(t *testing.T, a *App, pending bool) string {
	t.Helper()
	list, err := asked(a).ListNotifications(runstatus.Whose{Remote: "homelab"}, notifications.Filter{Pending: pending}, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(list))
	for i, n := range list {
		out[i] = n.ID
	}
	return strings.Join(out, " ")
}

func mirrors(t *testing.T, here, there *App) func() bool {
	return func() bool {
		copied, ok := snapshot(t, here)
		theirs, err := asked(there).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
		if !ok || err != nil || len(copied.Notifications) != len(theirs.Notifications) {
			return false
		}
		for _, n := range theirs.Notifications {
			i := slices.IndexFunc(copied.Notifications, func(c notifications.Standing) bool { return c.ID == n.ID })
			if i < 0 || copied.Notifications[i].Waiting != n.Waiting || copied.Notifications[i].Title != n.Title {
				return false
			}
		}
		return true
	}
}

func notify(t *testing.T, there *App, title string, waits bool, at time.Time) notifications.Notification {
	t.Helper()
	body := ""
	if waits {
		body = "look"
	}
	if _, err := there.graph.automationNamed("nightly"); err != nil {
		writePrompt(t, there, "nightly", "autonomator.schedule: \"0 9 * * *\"\n")
	}
	n, err := notifyAt(there, notifications.Notification{Source: notifications.SourceRun, Title: title, Body: body, Acknowledge: waits, Target: runstatus.Target{Hook: "nightly", Section: "routines", Run: "r-" + title}}, at)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func q(n notifications.Notification) string { return "homelab:" + n.ID }

func TestRemoteNotificationsDelivered(t *testing.T) {
	here, other, there := testApp(t), testApp(t), testApp(t)
	useRemote(t, there)
	setRemote(t, other, "me@homelab")
	following(t, other)
	setRemote(t, here, "me@homelab")
	pass := following(t, here)
	waitUntil(t, "both connected", func() bool {
		_, a := statusRemote(t, here)
		_, b := statusRemote(t, other)
		return a != nil && b != nil && a.State == runstatus.RemoteConnected && b.State == runstatus.RemoteConnected
	})
	at := time.Now()
	first := notify(t, there, "first", false, at)
	second := notify(t, there, "second", false, at)
	third := notify(t, there, "third", false, at.Add(time.Millisecond))
	all := q(first) + " " + q(second) + " " + q(third)
	waitUntil(t, "pending on both", func() bool { return listed(t, here, true) == all && listed(t, other, true) == all })

	if marked, err := asked(here).MarkDelivered([]string{q(first)}, new(time.Now())); err != nil || !slices.Equal(marked, []string{q(first)}) {
		t.Fatal(marked, err)
	}
	if got := listed(t, here, true); got != q(second)+" "+q(third) {
		t.Fatalf("one made at the same time still pending: %s", got)
	}
	if got := listed(t, other, true); got != all {
		t.Fatalf("the other client's changed: %s", got)
	}
	if n, _ := ok(asked(there).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}))(t).Get(second.ID); n.DeliveredAt != nil {
		t.Fatal("delivered on the remote")
	}
	if err := remote.Delete(here.Layout.Remotes(), "homelab"); err != nil {
		t.Fatal(err)
	}
	setRemote(t, here, "me@homelab")
	pass()
	if got := listed(t, here, true); got != q(second)+" "+q(third) {
		t.Fatalf("removed and added again between passes: %s", got)
	}
	if _, err := asked(here).Delete(Remotes, "homelab"); err != nil {
		t.Fatal(err)
	}
	pass()
	if _, ok := snapshot(t, here); ok {
		t.Fatal("a pass without it kept what it published")
	}
	setRemote(t, here, "me@homelab")
	pass()
	waitUntil(t, "back", mirrors(t, here, there))
	if got := listed(t, here, true); got != "" {
		t.Fatalf("added again, what came before popped up: %s", got)
	}
}

func TestARemoteIsFollowed(t *testing.T) {
	here, there := testApp(t), testApp(t)
	p := useRemote(t, there)
	before := notify(t, there, "before", true, time.Now().Add(-time.Minute))
	old := notify(t, there, "old", false, time.Now().Add(-30*time.Second))
	setSetup(p)
	setRemote(t, here, "me@homelab")
	pass := following(t, here)

	waitUntil(t, "what it had, on connecting", mirrors(t, here, there))
	if got := listed(t, here, false); got != q(before)+" "+q(old) {
		t.Fatalf("listed: %s", got)
	}
	if got := listed(t, here, true); got != "" {
		t.Fatalf("made before the session, they don't pop up: %s", got)
	}
	waitUntil(t, "its status and rows", func() bool {
		_, r := statusRemote(t, here)
		return r != nil && r.State == runstatus.RemoteConnected && compact(publishedBy(here).Rows["automations"]) == `[{"name":"nightly"}]`
	})
	if s, _ := statusRemote(t, here); fromRemote(s) {
		t.Fatalf("connected and well, it's red: %+v", s)
	}

	setSetup(p, "Sign in")
	waitUntil(t, "its red", func() bool {
		s, _ := statusRemote(t, here)
		return s.Head().Status.Health == runstatus.HealthError && fromRemote(s)
	})
	if own := ok(here.graph.statusNow())(t).whole.own.drawn(); own.Head().Status.Health == runstatus.HealthError || fromRemote(own.Snapshot) {
		t.Fatalf("its own status, which it serves, has its remote's: %+v", own)
	}

	p.setRows("automations", `[{"name":"nightly"},{"name":"backup"}]`)
	setSetup(p, "again")
	waitUntil(t, "its status", func() bool {
		s, _ := statusRemote(t, here)
		return slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool { return strings.HasSuffix(r.Text, "again") })
	})
	p.setRows("streams", `[{"name":"cal"}]`)
	setSetup(p)
	waitUntil(t, "the new rows", func() bool {
		return compact(publishedBy(here).Rows["automations"]) == `[{"name":"nightly"},{"name":"backup"}]` && compact(publishedBy(here).Rows["streams"]) == `[{"name":"cal"}]`
	})

	after := notify(t, there, "after", false, time.Now())
	waitUntil(t, "one made in the session", mirrors(t, here, there))
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("made in the session, it's pending: %s", got)
	}
	if _, err := asked(there).Acknowledge([]string{before.ID}, false); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "acknowledged there", mirrors(t, here, there))
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("an acknowledgement popped one up again: %s", got)
	}

	reset := notify(t, there, "reset", true, time.Now())
	waitUntil(t, "one to lose", mirrors(t, here, there))
	if err := there.graph.writer.apply(&changeOf[*notifyTool]{there.graph.notifyTool(), func(_ state.Write, n *notifyTool) error { return n.notices().Drop(reset.ID) }}); err != nil {
		t.Fatal(err)
	}
	p.drop()
	missed := notify(t, there, "missed", true, time.Now().Add(time.Second))
	waitUntil(t, "back on reconnecting", func() bool {
		f, _ := snapshot(t, here)
		return strings.Contains(ids(f.Notifications), missed.ID)
	})
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("what came while disconnected popped up: %s", got)
	}
	if f, _ := snapshot(t, here); strings.Contains(ids(f.Notifications), reset.ID) {
		t.Fatalf("one the remote no longer keeps still waits here: %s", ids(f.Notifications))
	}

	setRemote(t, here, "me@moved")
	pass()
	waitUntil(t, "moved, unreachable", func() bool {
		s, r := statusRemote(t, here)
		return r != nil && r.State == runstatus.RemoteUnreachable && s.Head().Status.Health == runstatus.HealthError && fromRemote(s)
	})
	if s, _ := statusRemote(t, here); !slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool { return r.Remote == "homelab" && strings.Contains(r.Fix, "me@moved") }) {
		t.Fatalf("%+v", s.Reaching())
	}
}

func TestWhatARemoteTellsAsItsNewVersionStartsPopsUp(t *testing.T) {
	here, there := testApp(t), testApp(t)
	p := useRemote(t, there)
	notify(t, there, "before", false, time.Now().Add(-time.Minute))
	setRemote(t, here, "me@homelab")
	following(t, here)
	waitUntil(t, "what it had", mirrors(t, here, there))
	sessions := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return len(p.sessions)
	}
	was := sessions()
	p.replace(t)
	time.Sleep(300 * time.Millisecond)
	if sessions() != was {
		t.Fatal("already reconnected: this test needs the gap between the two sessions")
	}
	updated := notify(t, there, "updated", false, time.Now())
	waitUntil(t, "the next session's replay", mirrors(t, here, there))
	if got := listed(t, here, true); got != q(updated) {
		t.Fatalf("pending: %q, want only what it told between its two versions, %q", got, q(updated))
	}
}

func TestARemoteThatDoesntLoadIsItsOwnProblem(t *testing.T) {
	here, there := testApp(t), testApp(t)
	useRemote(t, there)
	setRemote(t, here, "me@homelab")
	nas := remote.Path(here.Layout.Remotes(), "nas")
	writeFile(t, filepath.Join(here.Layout.Remotes(), "pi.json"), `{"name":"pi","state":"connected"}`)
	writeFile(t, nas, "destination: me@nas\nport: 22\n")
	pass := following(t, here)
	state := func(name string) runstatus.Remote {
		all := ok(asked(here).Remotes())(t)
		if i := slices.IndexFunc(all, func(r runstatus.Remote) bool { return r.Name == name }); i >= 0 {
			return all[i]
		}
		return runstatus.Remote{}
	}
	waitUntil(t, "the good one connected", func() bool { return state("homelab").State == runstatus.RemoteConnected })
	about := func(name string) (own []runstatus.Reason) {
		s, _ := statusRemote(t, here)
		for _, r := range s.Reaching() {
			if r.Node == remoteKey+name {
				own = append(own, r)
			}
		}
		return own
	}
	if own := about("nas"); len(own) != 1 || !strings.HasPrefix(own[0].Text, "the remote nas doesn't load: nas.yaml: ") || len(state("nas").Problems) != 1 || state("nas").Problems[0].Text != own[0].Text || len(about("homelab")) != 0 || !state("pi").Since.IsZero() || state("pi").Name != "" {
		t.Fatalf("%+v, all %+v", own, ok(asked(here).Remotes())(t))
	}
	if _, err := asked(here).OnRemote(t.Context(), "nas", "status", nil); err == nil || !strings.Contains(err.Error(), "doesn't load") {
		t.Fatalf("asked one that doesn't load: %v", err)
	}
	since := state("homelab").Since
	writeFile(t, remote.Path(here.Layout.Remotes(), "homelab"), "# the one upstairs\ndestination: me@homelab\n")
	writeFile(t, nas, "destination: me@nas\n")
	pass()
	waitUntil(t, "the mended one tried", func() bool { return state("nas").State == runstatus.RemoteUnreachable })
	if now := state("homelab"); now.State != runstatus.RemoteConnected || !now.Since.Equal(since) {
		t.Fatalf("a comment reconnected it: %+v", now)
	}
	if _, err := asked(here).Delete(Remotes, "nas"); err != nil || exists(nas) || state("nas").Name != "" {
		t.Fatalf("%v, its file %v, %+v", err, exists(nas), state("nas"))
	}
}
