package runstatus

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func up(name string, h Health, reasons ...Reason) Remote {
	return Remote{Name: name, State: RemoteConnected, Since: t0, SchedulerAlive: true, Health: h, Reasons: reasons}
}

func withLocal(t *testing.T, local Health) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run-status.json")
	setups := map[string]Setup{}
	if local != HealthNone {
		setups["a"] = Setup{Enabled: true}
	}
	if err := Sync(path, setups, t0); err != nil {
		t.Fatal(err)
	}
	switch local {
	case HealthError:
		if err := Record(path, "a", Run{StartedAt: t0, Outcome: OutcomeFailed, Reason: "boom"}, t0); err != nil {
			t.Fatal(err)
		}
	case HealthAttention:
		if err := SetWaiting(path, func() ([]Waiting, error) { return []Waiting{{ID: "1", Title: "x"}}, nil }, t0); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func setRemotes(t *testing.T, path string, remotes ...Remote) *Status {
	t.Helper()
	if err := SetRemotes(path, remotes, t0); err != nil {
		t.Fatal(err)
	}
	return load(t, path)
}

func TestRemotesRollUp(t *testing.T) {
	failed := Reason{Routine: "nightly", Text: "nightly failed", Failed: true}
	ack := Reason{Acknowledge: true, Text: "Needs acknowledgement"}
	for name, tc := range map[string]struct {
		local   Health
		remotes []Remote
		want    Health
	}{
		"local ok, remote error":           {HealthOK, []Remote{up("homelab", HealthError, failed)}, HealthError},
		"local error, remote attention":    {HealthError, []Remote{up("homelab", HealthAttention, ack)}, HealthError},
		"local attention, remote ok":       {HealthAttention, []Remote{up("homelab", HealthOK)}, HealthAttention},
		"local ok, remote attention":       {HealthOK, []Remote{up("homelab", HealthAttention, ack)}, HealthAttention},
		"nothing local, remote ok":         {HealthNone, []Remote{up("homelab", HealthOK)}, HealthOK},
		"nothing anywhere":                 {HealthNone, []Remote{up("homelab", HealthNone)}, HealthNone},
		"remote attention, another error":  {HealthOK, []Remote{up("a", HealthAttention, ack), up("b", HealthError, failed)}, HealthError},
		"unreachable, last seen green":     {HealthOK, []Remote{{Name: "homelab", State: RemoteUnreachable, Since: t0, SchedulerAlive: true, Health: HealthOK}}, HealthError},
		"incompatible":                     {HealthNone, []Remote{{Name: "homelab", State: RemoteIncompatible, Since: t0, Health: HealthOK, Problem: "it runs 7.0.0, this is 6.0.0"}}, HealthError},
		"connected, its scheduler is dead": {HealthOK, []Remote{{Name: "homelab", State: RemoteConnected, Since: t0, Health: HealthOK}}, HealthError},
	} {
		s := setRemotes(t, withLocal(t, tc.local), tc.remotes...)
		if s.Health != tc.want {
			t.Errorf("%s: %s, want %s (%+v)", name, s.Health, tc.want, s.Reasons)
		}
		if (s.Health == HealthNone || s.Health == HealthOK) != (len(s.Reasons) == 0) {
			t.Errorf("%s: %s with reasons %+v", name, s.Health, s.Reasons)
		}
	}
}

func TestRemoteBusyRollsUp(t *testing.T) {
	busy := up("homelab", HealthOK)
	busy.Busy = true
	if s := setRemotes(t, withLocal(t, HealthOK), busy); !s.Busy || s.Own(t0).Busy {
		t.Fatalf("a busy remote: busy %v, own %v", s.Busy, s.Own(t0).Busy)
	}
	busy.State = RemoteUnreachable
	if s := setRemotes(t, withLocal(t, HealthOK), busy); s.Busy || s.Remotes[0].Busy {
		t.Fatalf("an unreachable remote is busy: %+v", s.Remotes)
	}
}

func TestRemoteReasons(t *testing.T) {
	failed := Reason{Routine: "nightly", Text: "nightly failed", Failed: true, Run: "nightly-1"}
	s := setRemotes(t, withLocal(t, HealthError),
		up("b", HealthError, failed),
		Remote{Name: "a", State: RemoteUnreachable, Since: t0.Add(-time.Hour), Problem: "ssh: no route", Health: HealthOK, Reasons: []Reason{failed}},
		Remote{Name: "c", State: RemoteConnected, Since: t0, Health: HealthOK},
		Remote{Name: "d", State: RemoteIncompatible, Since: t0, Problem: "it runs 7.0.0, this is 6.0.0"},
		up("e", HealthError),
	)
	var got []string
	for _, r := range s.Reasons {
		got = append(got, r.Remote+"|"+r.Routine+"|"+r.Text+"|"+r.Detail+"|"+r.Run)
	}
	want := []string{
		"|a|a failed|boom|",
		"a||a can't be reached (since " + when(t0.Add(-time.Hour), t0) + ")|ssh: no route|",
		"b|b:nightly|b: nightly failed||b:nightly-1",
		"c||c's scheduler isn't running||",
		"d||d runs an incompatible version (since " + when(t0, t0) + ")|it runs 7.0.0, this is 6.0.0|",
		"e||e has a problem||",
	}
	if !slices.Equal(got, want) {
		t.Errorf("reasons:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, r := range s.Remotes {
		if r.Name != "b" && r.Name != "e" && (r.Health != HealthError || r.Reasons != nil) {
			t.Errorf("%s isn't red without its old reasons: %+v", r.Name, r)
		}
	}
}

func TestRemoteSetupReasonIsTheRemotes(t *testing.T) {
	setup := Reason{Setup: true, Text: "Setup has 1 step left"}
	s := setRemotes(t, withLocal(t, HealthOK), up("homelab", HealthError, setup))
	if len(s.Reasons) != 1 || s.Reasons[0].Setup || s.Reasons[0].Remote != "homelab" || s.Reasons[0].Text != "homelab: Setup has 1 step left" {
		t.Fatalf("%+v", s.Reasons)
	}
}

func TestRedWinsWhateverArrivesFirst(t *testing.T) {
	path := withLocal(t, HealthOK)
	ack := Reason{Acknowledge: true, Text: "Needs acknowledgement"}
	expect := func(step string, want Health) {
		t.Helper()
		s := load(t, path)
		if s.Health != want || (want == HealthError) != slices.ContainsFunc(s.Reasons, func(r Reason) bool { return !r.Acknowledge }) {
			t.Fatalf("%s: %s, want %s (%+v)", step, s.Health, want, s.Reasons)
		}
	}
	setRemotes(t, path, up("homelab", HealthError))
	expect("remote error", HealthError)
	setRemotes(t, path, up("homelab", HealthError), up("nas", HealthAttention, ack))
	expect("remote error, then another's attention", HealthError)
	if err := SetWaiting(path, func() ([]Waiting, error) { return []Waiting{{ID: "1", Title: "x"}}, nil }, t0); err != nil {
		t.Fatal(err)
	}
	expect("then local attention", HealthError)
	if err := Heartbeat(path, t0, time.Minute); err != nil {
		t.Fatal(err)
	}
	expect("after a heartbeat", HealthError)
	setRemotes(t, path, up("homelab", HealthOK), up("nas", HealthAttention, ack))
	expect("remote cleared", HealthAttention)
	setRemotes(t, path, up("homelab", HealthOK), Remote{Name: "nas", State: RemoteUnreachable, Since: t0})
	expect("attention, then unreachable", HealthError)
}

func TestPingsDontRewriteRunStatus(t *testing.T) {
	path := withLocal(t, HealthOK)
	seen := t0
	r := up("homelab", HealthOK)
	setRemotes(t, path, r)
	before, _ := os.ReadFile(path)
	for i := 1; i <= 3; i++ {
		seen = seen.Add(15 * time.Second)
		r.LastSeen = &seen
		if err := SetRemotes(path, []Remote{r}, seen); err != nil {
			t.Fatal(err)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("a connected remote's pings rewrote run status:\n%s", after)
	}
	r.RowsRevision++
	if s := setRemotes(t, path, r); s.Remotes[0].RowsRevision != 1 {
		t.Errorf("a revision didn't reach run status: %+v", s.Remotes)
	}
}

func TestOwnStatusIsThisCoresAlone(t *testing.T) {
	s := setRemotes(t, withLocal(t, HealthNone), up("homelab", HealthOK))
	if own := s.Own(t0); s.Health != HealthOK || own.Health != HealthNone || own.Summary != "No routines enabled" {
		t.Errorf("nothing on here, a remote ok: %s; own %s %q", s.Health, own.Health, own.Summary)
	}
	s = setRemotes(t, withLocal(t, HealthAttention), up("homelab", HealthAttention, Reason{Acknowledge: true, Text: "Needs acknowledgement"}))
	own := s.Own(t0)
	if own.Health != HealthAttention || own.PendingAcknowledgements != 1 || len(own.Reasons) != 1 || own.Reasons[0].Remote != "" {
		t.Errorf("attention here and on a remote: own %s %d %+v", own.Health, own.PendingAcknowledgements, own.Reasons)
	}
	s = setRemotes(t, withLocal(t, HealthOK), up("homelab", HealthAttention, Reason{Acknowledge: true, Text: "Needs acknowledgement"}))
	if own := s.Own(t0); own.Health != HealthOK || own.PendingAcknowledgements != 0 || len(own.Reasons) != 0 {
		t.Errorf("attention only on a remote: own %s %d %+v", own.Health, own.PendingAcknowledgements, own.Reasons)
	}
}

func TestOwnStatusLeavesRemotesOut(t *testing.T) {
	path := withLocal(t, HealthOK)
	s := setRemotes(t, path, Remote{Name: "homelab", State: RemoteUnreachable, Since: t0})
	own := s.Own(t0)
	if own.Remotes != nil || own.Health != HealthOK || len(own.Reasons) != 0 {
		t.Errorf("own status: %s %+v %+v", own.Health, own.Reasons, own.Remotes)
	}
	if s.Health != HealthError || len(s.Remotes) != 1 {
		t.Errorf("Own changed the status it came from: %s %+v", s.Health, s.Remotes)
	}
}

func TestRemoteEnumsMatchConstants(t *testing.T) {
	f, _ := reflect.TypeOf(Remote{}).FieldByName("State")
	if got := f.Tag.Get("jsonschema"); got != "enum="+string(RemoteConnected)+",enum="+string(RemoteUnreachable)+",enum="+string(RemoteIncompatible) {
		t.Errorf("state enum = %s", got)
	}
	h, _ := reflect.TypeOf(Remote{}).FieldByName("Health")
	sh, _ := reflect.TypeOf(Status{}).FieldByName("Health")
	if h.Tag.Get("jsonschema") != sh.Tag.Get("jsonschema") {
		t.Errorf("a remote's health enum = %s", h.Tag.Get("jsonschema"))
	}
}
