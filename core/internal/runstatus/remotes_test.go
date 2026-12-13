package runstatus

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func up(name string, h Health, reasons ...Reason) Remote {
	return Remote{Name: name, State: RemoteConnected, Since: t0, SchedulerAlive: true, Health: h, Reasons: reasons}
}

func withLocal(t *testing.T, local Health) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run-status.json")
	setups := map[string]Setup{}
	if local != HealthNone {
		setups["a"] = Setup{Entry: Entry{Enabled: true}}
	}
	if err := Sync(path, setups, t0); err != nil {
		t.Fatal(err)
	}
	switch local {
	case HealthError:
		if err := Record(path, "a", Shown{Section: "routines"}, Run{StartedAt: t0, Outcome: OutcomeFailed, Reason: "boom"}, t0); err != nil {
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

func TestRemoteReasons(t *testing.T) {
	failed := Reason{Hook: "nightly", Text: "nightly failed", Failed: true, Run: "nightly-1"}
	s := setRemotes(t, withLocal(t, HealthError),
		up("b", HealthError, failed),
		Remote{Name: "a", State: RemoteUnreachable, Since: t0.Add(-time.Hour), Problem: "ssh: no route", Health: HealthOK, Reasons: []Reason{failed}},
		Remote{Name: "c", State: RemoteConnected, Since: t0, Health: HealthOK},
		Remote{Name: "d", State: RemoteIncompatible, Since: t0, Problem: "it runs 7.0.0, this is 6.0.0"},
		up("e", HealthError),
	)
	var got []string
	for _, r := range s.Reasons {
		got = append(got, r.Remote+"|"+r.Hook+"|"+r.Text+"|"+r.Detail+"|"+r.Run)
	}
	want := []string{
		"|a|a failed|boom|",
		"a||a can't be reached (since " + words.Soon(t0.Add(-time.Hour), t0) + ")|ssh: no route|",
		"b|b:nightly|b: nightly failed||b:nightly-1",
		"c||c's scheduler isn't running||",
		"d||d runs an incompatible version (since " + words.Soon(t0, t0) + ")|it runs 7.0.0, this is 6.0.0|",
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

func TestOwnStatusIsThisCoresAlone(t *testing.T) {
	s := setRemotes(t, withLocal(t, HealthNone), up("homelab", HealthOK))
	if own := s.Own(t0); s.Health != HealthOK || own.Health != HealthNone || own.Summary != "" {
		t.Errorf("nothing on here, a remote ok: %s; own %s %q", s.Health, own.Health, own.Summary)
	}
	s = setRemotes(t, withLocal(t, HealthAttention), up("homelab", HealthAttention, Reason{Target: Target{Action: "show-notifications"}, Health: HealthAttention, Text: "Needs acknowledgement"}))
	own := s.Own(t0)
	if own.Health != HealthAttention || own.PendingAcknowledgements != 1 || len(own.Reasons) != 1 || own.Reasons[0].Remote != "" {
		t.Errorf("attention here and on a remote: own %s %d %+v", own.Health, own.PendingAcknowledgements, own.Reasons)
	}
	s = setRemotes(t, withLocal(t, HealthOK), up("homelab", HealthAttention, Reason{Target: Target{Action: "show-notifications"}, Health: HealthAttention, Text: "Needs acknowledgement"}))
	if own := s.Own(t0); own.Health != HealthOK || own.PendingAcknowledgements != 0 || len(own.Reasons) != 0 {
		t.Errorf("attention only on a remote: own %s %d %+v", own.Health, own.PendingAcknowledgements, own.Reasons)
	}
}

func TestRemotesRollUp(t *testing.T) {
	failed := Reason{Hook: "nightly", Text: "nightly failed", Failed: true}
	ack := Reason{Target: Target{Action: "show-notifications"}, Health: HealthAttention, Text: "Needs acknowledgement"}
	for name, tc := range map[string]struct {
		local   Health
		remotes []Remote
		want    Health
	}{
		"local ok, remote error":           {HealthOK, []Remote{up("homelab", HealthError, failed)}, HealthError},
		"local error, remote attention":    {HealthError, []Remote{up("homelab", HealthAttention, ack)}, HealthError},
		"local ok, remote attention":       {HealthOK, []Remote{up("homelab", HealthAttention, ack)}, HealthAttention},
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
