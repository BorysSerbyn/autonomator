package settings

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Day is a duration setting's d: 24 hours.
const Day = 24 * time.Hour

// DurationText writes a duration the way duration settings are written: 20m,
// 12h, 1h30m, and whole days of a day or more as days (14d).
func DurationText(d time.Duration) string {
	if d >= Day && d%Day == 0 {
		return strconv.FormatInt(int64(d/Day), 10) + "d"
	}
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// ParseDuration reads a duration setting: a Go duration (15m, 72h), or one
// starting with whole days (14d, 1d12h).
func ParseDuration(s string) (time.Duration, error) {
	days, rest := int64(0), s
	if i := strings.IndexByte(s, 'd'); i > 0 {
		n, err := strconv.ParseInt(s[:i], 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("time: invalid duration %q", s)
		}
		days, rest = n, s[i+1:]
	}
	d := time.Duration(0)
	if rest != "" || days == 0 {
		var err error
		if d, err = time.ParseDuration(rest); err != nil {
			return 0, fmt.Errorf("time: invalid duration %q", s)
		}
	}
	return time.Duration(days)*Day + d, nil
}
