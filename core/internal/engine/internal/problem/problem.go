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
	By               []Named
	Untrusted        string
	Outcome          runstatus.Outcome
}

type Named interface{ Named() string }

func (p Problem) Err() error {
	if p.Fix == "" {
		return errors.New(p.Text)
	}
	return fmt.Errorf("%s: `%s`", p.Text, p.Fix)
}

func OnlyTrust(problems []Problem) bool {
	for _, p := range problems {
		if p.Untrusted == "" {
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
