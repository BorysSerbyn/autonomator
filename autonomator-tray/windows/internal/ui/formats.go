package ui

import (
	"fmt"
	"strings"
	"time"
)

func when(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	day := func(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local) }
	clock := t.Format("15:04")
	switch day(t).Sub(day(now)).Round(time.Hour) / (24 * time.Hour) {
	case 0:
		return "Today at " + clock
	case -1:
		return "Yesterday at " + clock
	case 1:
		return "Tomorrow at " + clock
	}
	return t.Format("2 Jan 2006") + " at " + clock
}

func cost(usd float64) string { return fmt.Sprintf("$%.2f", usd) }

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func capitalized(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
