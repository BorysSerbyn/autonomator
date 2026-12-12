package problem

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

type Named interface{ Named() string }

type Thing interface{ Name() string }

type Problem struct {
	What, Fix        string
	Permission, Open string
	About            Thing
	By               []Named
}

func (p Problem) Text() string {
	if len(p.By) == 0 {
		return p.What
	}
	return Spoken(p.By, p.What)
}

func Spoken(by []Named, predicate string) string {
	if slices.Contains(by, nil) {
		return "it " + predicate
	}
	who := make([]string, len(by))
	for i, d := range by {
		who[i] = d.Named()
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
