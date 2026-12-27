package engine

import (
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

func (u *unsaved) problems(says string) []problem.Problem {
	why := u.why.Load()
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
