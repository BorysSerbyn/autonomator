package words

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func Counted(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func Listed(all []string, last string) string {
	switch n := len(all); {
	case n < 2:
		return strings.Join(all, "")
	case n > 5:
		return strings.Join(all[:4], ", ") + fmt.Sprintf(" %s %d more", last, n-4)
	default:
		return strings.Join(all[:n-1], ", ") + " " + last + " " + all[n-1]
	}
}

func Capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func Uncapitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

const (
	LineCap = 500
	BodyCap = 4 << 10
)

func Clip(s string, most int) string {
	if len(s) <= most {
		return s
	}
	cut := most - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
