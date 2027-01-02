package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type unsaved struct{ why state.Value[string] }

func (u *unsaved) saved(w state.Write, what string, err error) {
	if err == nil {
		u.why.Store(w, nil)
		return
	}
	logf("%s can't be saved: %v", what, err)
	u.why.Store(w, new(innermost(err)))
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
