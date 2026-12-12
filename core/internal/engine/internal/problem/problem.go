package problem

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Named interface{ Named() string }

type Thing interface{ Name() string }

type Problem struct {
	What, Fix string
	About     Thing
	By        []Named
	Outcome   runstatus.Outcome
}

func (p Problem) Text() string {
	if len(p.By) == 0 {
		return p.What
	}
	return Spoken(p.By, p.What)
}

func Who(d Named) string {
	if d == nil {
		return "it"
	}
	return d.Named()
}

func Spoken(by []Named, predicate string) string {
	if slices.Contains(by, nil) {
		return Who(nil) + " " + predicate
	}
	who := make([]string, len(by))
	for i, d := range by {
		who[i] = Who(d)
	}
	if len(by) > 1 {
		predicate = strings.Replace(predicate, "needs ", "need ", 1)
	}
	return strings.Join(who, " and ") + " " + predicate
}

func (p Problem) Err() error {
	if p.Fix == "" {
		return errors.New(p.Text())
	}
	return fmt.Errorf("%s: `%s`", p.Text(), p.Fix)
}

func Capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
