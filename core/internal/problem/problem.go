package problem

import (
	"errors"
	"fmt"
	"strings"
)

type Problem struct {
	Text, Fix        string
	Permission, Open string
	Watcher          string
	Trust            bool
}

func (p Problem) Err() error {
	if p.Fix == "" {
		return errors.New(p.Text)
	}
	return fmt.Errorf("%s: `%s`", p.Text, p.Fix)
}

func (p Problem) AboutWatcher() string {
	if p.Watcher == "" {
		return ""
	}
	return strings.TrimPrefix(p.Text, "its watcher ")
}

func OnlyTrust(problems []Problem) bool {
	for _, p := range problems {
		if !p.Trust {
			return false
		}
	}
	return len(problems) > 0
}

func Capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
