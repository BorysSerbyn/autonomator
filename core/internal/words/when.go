package words

import "time"

func When(t, now time.Time) string {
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

func Soon(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	day := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.Local) }
	days := int(day(t).Sub(day(now)).Hours()/24 + 0.5)
	switch {
	case days == 0:
		return "today " + t.Format("15:04")
	case days == 1:
		return "tomorrow " + t.Format("15:04")
	case days > 1 && days < 7:
		return t.Format("Mon 15:04")
	default:
		return t.Format("Jan 2 15:04")
	}
}
