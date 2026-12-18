package update

import (
	"strings"
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local)
	quiet := func() Facts {
		return Facts{Now: now, Enabled: true, Current: "1.0.0", Latest: "v2.0.0", Downloadable: true, When: func(t, _ time.Time) string { return t.Format("15:04") }}
	}
	for _, tc := range []struct {
		name    string
		f       func(*Facts)
		install bool
		waiting string
	}{
		{name: "quiet", install: true},
		{name: "off", f: func(f *Facts) { f.Enabled = false }},
		{name: "a dev build", f: func(f *Facts) { f.Blocked = "a development build" }},
		{name: "installing", f: func(f *Facts) { f.Installing = true }},
		{name: "up to date", f: func(f *Facts) { f.Current = "2.0.0" }},
		{name: "none found yet", f: func(f *Facts) { f.Latest = "" }},
		{name: "no download", f: func(f *Facts) { f.Downloadable = false }, waiting: "has no download"},
		{name: "a run", f: func(f *Facts) { f.Busy = "standup is running" }, waiting: "once nothing is running (standup is running)"},
		{name: "failed", f: func(f *Facts) { f.Failed, f.FailedAt = "v2.0.0", now.Add(-time.Hour) }, waiting: "didn't finish; it's tried again after 11:00"},
		{name: "failed long ago", f: func(f *Facts) { f.Failed, f.FailedAt = "v2.0.0", now.Add(-25*time.Hour) }, install: true},
		{name: "an older one failed", f: func(f *Facts) { f.Failed, f.FailedAt = "v1.9.0", now.Add(-time.Hour) }, install: true},
	} {
		f := quiet()
		if tc.f != nil {
			tc.f(&f)
		}
		plan := Decide(f)
		if (plan.Install != "") != tc.install || (tc.install && plan.Install != "v2.0.0") {
			t.Errorf("%s: install %q", tc.name, plan.Install)
		}
		if tc.waiting == "" && plan.Waiting != "" || !strings.Contains(plan.Waiting, tc.waiting) {
			t.Errorf("%s: waiting %q, want %q", tc.name, plan.Waiting, tc.waiting)
		}
	}
}
