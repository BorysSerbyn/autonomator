package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type loginShell struct {
	leafOfTheApp
	tending
	read   looper.Value[loginPathRead]
	keeper *looper.Hook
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

func readLoginPath(_ context.Context, by looper.Fired) (looper.Change[*loginShell], error) {
	var read loginPathRead
	path, err := readLoginShellPath()
	if err != nil {
		read.Unread = fmt.Sprintf("%v (keeping %s)", err, os.Getenv("PATH"))
		by.Again(loginPathAgain)
	} else {
		read.Path = path
	}
	return func(w looper.Write, n *loginShell) error { return n.read.Holds(w, read) }, nil
}

func (n *loginShell) use() looper.Job {
	r := n.read.Load()
	if r == nil || r.Unread != "" {
		return looper.Job{}
	}
	return looper.Do(func(context.Context) error {
		if err := sysenv.UseLoginShellPath(r.Path); err != nil {
			return err
		}
		if err := atomicfile.Write(n.g.app.Layout.LoginPath(), []byte(r.Path)); err != nil {
			return fmt.Errorf("commands started from here won't have the login shell's PATH: %w", err)
		}
		return nil
	})
}

func (n *loginShell) Key() string { return n.Name() }

func (g *graph) readsTheLoginPath(ctx context.Context) {
	_ = g.says(ctx, aCheck.to(g.loginShell()))
	g.usesTheLoginPath(ctx)
}

func (g *graph) usesTheLoginPath(ctx context.Context) {
	_ = errors.Join(g.OnceBuilt(ctx), g.onceDone(ctx, g.loginShell().checker), g.onceDone(ctx, g.loginShell().keeper))
}
