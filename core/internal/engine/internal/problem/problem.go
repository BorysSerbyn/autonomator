package problem

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/former"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Problem struct {
	Text, Fix        string
	Permission, Open string
	By               []DependentView
	Untrusted        string
	Outcome          runstatus.Outcome
}

type DependentView struct {
	Kind string `json:"kind" jsonschema:"enum=plugin,enum=program,enum=hook,enum=stream"`
	Name string `json:"name"`
}

func (v *DependentView) UnmarshalJSON(b []byte) error {
	type plain DependentView
	return former.Unmarshal(b, (*plain)(v))
}

func (p Problem) Err() error {
	if p.Fix == "" {
		return errors.New(p.Text)
	}
	return fmt.Errorf("%s: `%s`", p.Text, p.Fix)
}

func (p Problem) About(v DependentView) string {
	if !slices.Equal(p.By, []DependentView{v}) {
		return ""
	}
	return strings.TrimPrefix(p.Text, "its "+v.Kind+" ")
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
