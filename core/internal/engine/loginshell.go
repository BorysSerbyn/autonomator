package engine

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type loginShell struct {
	kindless
	unread atomic.Pointer[string]
}

func (*loginShell) Name() string { return "login shell" }

func (n *loginShell) Problems() []problem.Problem {
	if why := n.unread.Load(); why != nil && *why != "" {
		return []problem.Problem{{What: said.T("can't read the login shell's PATH: " + *why), Severity: problem.Attention}}
	}
	return nil
}

const loginPathAgain = time.Minute

func readLoginPath(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	why := ""
	if err := saveLoginPath(a.Layout.LoginPath()); err != nil {
		why = fmt.Sprintf("%v (keeping %s)", err, os.Getenv("PATH"))
		d.Again(loginPathAgain)
	}
	n, _ := known(a.graph, &loginShell{})
	return []Mutation{foundOn(n, &n.unread, why)}, nil
}

func (n *loginShell) Key() string { return n.Name() }
