package engine

import (
	"errors"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type unsaved struct{ why value[string] }

func (u *unsaved) saved(what string, err error) {
	if err == nil {
		u.why.Store(nil)
		return
	}
	logf("%s can't be saved: %v", what, err)
	u.why.Store(new(innermost(err)))
}

type saidByItsThing struct{ error }

func (e saidByItsThing) Unwrap() error { return e.error }

func notSaidYet(err error) error {
	if _, is := errors.AsType[saidByItsThing](err); is {
		return nil
	}
	return err
}

func notSaved(why *string, says string) []problem.Problem {
	if why == nil {
		return nil
	}
	return []problem.Problem{{What: said.T(says + ": " + *why), Severity: problem.Error}}
}

func innermost(err error) string {
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		var whys []string
		for _, inner := range e.Unwrap() {
			if why := innermost(inner); !slices.Contains(whys, why) {
				whys = append(whys, why)
			}
		}
		return strings.Join(whys, "; ")
	case interface{ Unwrap() error }:
		if inner := e.Unwrap(); inner != nil {
			return innermost(inner)
		}
	}
	return err.Error()
}
