package claudecode

import (
	"testing"
	"time"
)

func TestPlanLimitError(t *testing.T) {
	now := time.Date(2026, 11, 20, 14, 0, 0, 0, time.Local)
	for msg, want := range map[string]time.Time{
		"You've hit your session limit · resets 3:45pm":                          time.Date(2026, 11, 20, 15, 45, 0, 0, time.Local),
		"You've hit your session limit · resets 9am":                             time.Date(2026, 11, 21, 9, 0, 0, 0, time.Local),
		"You've hit your weekly limit · resets Mon 12:00am":                      time.Date(2026, 11, 23, 0, 0, 0, 0, time.Local),
		"You've hit your weekly limit · resets Nov 25 4pm":                       time.Date(2026, 11, 25, 16, 0, 0, 0, time.Local),
		"You've hit your session limit":                                          {},
		"You've hit your 5-hour limit · resets 3:40pm (America/Toronto)":         time.Date(2026, 11, 20, 15, 40, 0, 0, time.Local),
		"You've hit your weekly limit · resets Dec 18 at 10pm (America/Toronto)": time.Date(2026, 12, 18, 22, 0, 0, 0, time.Local),
		"You've hit your 5-hour limit · resets 1:59pm":                           time.Date(2026, 11, 20, 13, 59, 0, 0, time.Local),
		"You've hit your weekly limit · resets 1:30pm":                           time.Date(2026, 11, 21, 13, 30, 0, 0, time.Local),
		"You've hit your weekly limit · resets Nov 20 at 2pm":                    time.Date(2026, 11, 20, 14, 0, 0, 0, time.Local),
	} {
		e := planLimitError(msg, now)
		if e == nil || !e.ResetsAt.Equal(want) {
			t.Errorf("%q: %+v, want reset %v", msg, e, want)
		}
	}
	if e := planLimitError("You've hit your weekly limit · resets Mon 12:00am", now); e.Window != "weekly" {
		t.Errorf("window %q", e.Window)
	}
	if e := planLimitError("You've hit your 5-hour limit · resets 3:40pm (America/Toronto)", now); e == nil || e.Window != "session" {
		t.Errorf("the 5-hour limit read as %+v, want the session window", e)
	}
	if planLimitError("rate limited by the server", now) != nil {
		t.Error("an unrelated error read as a plan limit")
	}
}
