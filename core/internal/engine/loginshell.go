package engine

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type loginShell struct {
	kindless
	read   atomic.Pointer[loginPathRead]
	keeper *Actuator
}

type loginPathRead struct{ Path, Unread string }

func (*loginShell) Name() string { return "login shell" }

func (n *loginShell) Verdict() statustree.Verdict {
	if r := n.read.Load(); r != nil && r.Unread != "" {
		return statustree.Verdict{Problems: []problem.Problem{{What: said.T("can't read the login shell's PATH: " + r.Unread), Severity: problem.Attention}}}
	}
	return statustree.Verdict{}
}

const (
	loginPathAgain   = time.Minute
	keepingLoginPath = "use the login shell's PATH"
)

var readLoginShellPath = sysenv.LoginShellPath

func readLoginPath(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	var read loginPathRead
	path, err := readLoginShellPath()
	if err != nil {
		read.Unread = fmt.Sprintf("%v (keeping %s)", err, os.Getenv("PATH"))
		d.Again(loginPathAgain)
	} else {
		read.Path = path
	}
	n, _ := known(a.graph, &loginShell{})
	return []Mutation{foundOn(n, &n.read, read)}, nil
}

func (n *loginShell) bring(g *graph) {
	n.keeper = g.actuator(keepingLoginPath, changeTo(n), said.Text{}, func(_ context.Context, d dispatch.Due) error {
		r := n.read.Load()
		if r == nil || r.Unread != "" {
			return nil
		}
		if err := sysenv.UseLoginShellPath(r.Path); err != nil {
			return err
		}
		if err := atomicfile.Write(g.app.Layout.LoginPath(), []byte(r.Path)); err != nil {
			d.Again(loginPathAgain)
			return fmt.Errorf("commands started from here won't have the login shell's PATH: %w", err)
		}
		return nil
	})
}

func (n *loginShell) elements() []ControlLoopElement { return []ControlLoopElement{n.keeper} }
func (n *loginShell) Below() []statustree.Node       { return brought(n.keeper) }

func (n *loginShell) Key() string { return n.Name() }
