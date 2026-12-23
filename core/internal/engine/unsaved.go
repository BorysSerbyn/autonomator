package engine

import (
	"slices"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type unsaved struct{ why atomic.Pointer[string] }

func (u *unsaved) saved(what string, err error) (moved bool) {
	was := u.why.Load()
	if err == nil {
		u.why.Store(nil)
		return was != nil
	}
	logf("%s can't be saved: %v", what, err)
	why := innermost(err)
	u.why.Store(&why)
	return was == nil || *was != why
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
