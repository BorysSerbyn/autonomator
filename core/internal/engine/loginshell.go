package engine

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type loginShell struct {
	leafOfTheApp
	tending
	read   value[loginPathRead]
	keeper *Actuator
}

type loginPathRead struct{ Path, Unread string }

func (*loginShell) Name() string { return "login shell" }

func (g *graph) loginShell() *loginShell { return known(g, &loginShell{}) }

func loginShellJudged(r *loginPathRead, hooks hooksGo) (v statustree.Verdict) {
	if r != nil && r.Unread != "" {
		v.Problems = []problem.Problem{{What: said.T("can't read the login shell's PATH: " + r.Unread), Severity: problem.Attention, Quiet: true}}
	}
	return hooks.shownIn(v)
}

const loginPathAgain = time.Minute

var readLoginShellPath = sysenv.LoginShellPath

func readLoginPath(_ context.Context, _ *App, j dispatch.Job) (ownChange[*loginShell], error) {
	var read loginPathRead
	path, err := readLoginShellPath()
	if err != nil {
		read.Unread = fmt.Sprintf("%v (keeping %s)", err, os.Getenv("PATH"))
		j.Again(loginPathAgain)
	} else {
		read.Path = path
	}
	return func(n *loginShell) error { return n.read.holds(read) }, nil
}

func (n *loginShell) use(a *App) task {
	r := n.read.Load()
	if r == nil || r.Unread != "" {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		if err := sysenv.UseLoginShellPath(r.Path); err != nil {
			return err
		}
		if err := atomicfile.Write(a.Layout.LoginPath(), []byte(r.Path)); err != nil {
			return fmt.Errorf("commands started from here won't have the login shell's PATH: %w", err)
		}
		if evaluating.Now(a.graph.backendsCLIIsMissing()) {
			return a.graph.run(ctx, a.graph.backend().checker)
		}
		return nil
	}}
}

func (n *loginShell) Key() string { return n.Name() }
