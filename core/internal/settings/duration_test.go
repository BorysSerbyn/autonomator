package settings

import (
	"testing"
	"time"
)

func TestDurationsInDays(t *testing.T) {
	for in, want := range map[string]time.Duration{"14d": 14 * Day, "1d12h": Day + 12*time.Hour, "90m": 90 * time.Minute} {
		if got, err := ParseDuration(in); err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v", in, got, err)
		}
	}
	for _, bad := range []string{"d", "xd", "-1d", "1d1", ""} {
		if _, err := ParseDuration(bad); err == nil {
			t.Errorf("ParseDuration(%q) accepted", bad)
		}
	}
	for d, want := range map[time.Duration]string{14 * Day: "14d", 36 * time.Hour: "36h", 12 * time.Hour: "12h"} {
		if got := DurationText(d); got != want {
			t.Errorf("DurationText(%v) = %q, want %q", d, got, want)
		}
	}
}
