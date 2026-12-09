package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

type Readiness struct {
	Config    RunConfig
	ConfigErr error
	Untrusted string
	TrustErr  error
	Problems  []Problem
	Tools     []llm.CheckedTool
	Warnings  []string

	trustFix string
}

func (rd Readiness) All() []Problem {
	if rd.ConfigErr != nil {
		return []Problem{{Text: rd.ConfigErr.Error()}}
	}
	all := slices.Clone(rd.Problems)
	switch {
	case rd.TrustErr != nil:
		all = append(all, Problem{Text: rd.TrustErr.Error()})
	case rd.Untrusted != "":
		all = append(all, Problem{Text: rd.Untrusted, Fix: rd.trustFix, Trust: true})
	}
	return all
}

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

func OnlyTrust(problems []Problem) bool {
	for _, p := range problems {
		if !p.Trust {
			return false
		}
	}
	return len(problems) > 0
}

func (p Problem) AboutWatcher() string {
	if p.Watcher == "" {
		return ""
	}
	return strings.TrimPrefix(p.Text, "its watcher ")
}

func (a *App) Assess(x *Hook) Readiness {
	rd := Readiness{trustFix: TrustCommand(x)}
	if rd.Config, rd.ConfigErr = a.RunConfig(x); rd.ConfigErr != nil {
		return rd
	}
	rd.Problems = append(x.problems(a), PermissionProblems(x.Name(), a.Permissions(x))...)
	rd.Untrusted, rd.TrustErr = a.Untrusted(x)
	if x.action.undeclaredOutcome() {
		rd.Warnings = append(rd.Warnings, routines.ErrNoOutcome.Error()+
			"; until it does, it can report only done or failed, told nothing of what done means")
	}
	return rd
}

func (rd *Readiness) Check(ctx context.Context, a *App, x *Hook) {
	if rd.ConfigErr == nil {
		x.check(ctx, a, rd)
	}
}
