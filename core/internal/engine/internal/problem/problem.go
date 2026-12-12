package problem

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Problem struct {
	Text, Fix        string
	Permission, Open string
	Stream           string
	Trust            bool
	Untrusted        string
	Outcome          runstatus.Outcome
}

func (p Problem) Err() error {
	if p.Fix == "" {
		return errors.New(p.Text)
	}
	return fmt.Errorf("%s: `%s`", p.Text, p.Fix)
}

func (p Problem) AboutStream() string {
	if p.Stream == "" {
		return ""
	}
	return strings.TrimPrefix(p.Text, "its stream ")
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
