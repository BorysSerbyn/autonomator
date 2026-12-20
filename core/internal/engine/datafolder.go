package engine

import (
	"context"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type dataFolder struct {
	kindless
	refused error
	reading atomic.Pointer[folderReading]
}

type folderReading struct {
	migration error
	leftAsIs  []string
	setAside  []string
	secrets   []problem.Problem
}

func (*dataFolder) Name() string   { return "data folder" }
func (*dataFolder) Notifies() bool { return true }

func (g *graph) dataFolder() *dataFolder {
	n, _ := known(g, &dataFolder{})
	return n
}

func readDataFolder(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	n := a.graph.dataFolder()
	return []Mutation{foundOn(n, &n.reading, folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()})}, nil
}

func (n *dataFolder) Problems() []problem.Problem {
	var out []problem.Problem
	if n.refused != nil {
		out = append(out, problem.Problem{What: said.TextOf(n.refused), Fix: said.T("run the version that converted it, or a later one (`", said.Cmd("update"), "` installs the latest release)"), Severity: problem.Error})
	}
	f := n.reading.Load()
	if f == nil {
		return out
	}
	fixIt := said.T("fix what it says: the next command tries again")
	if f.migration != nil {
		out = append(out, setupProblem(said.T("the data folder can't be converted: "+f.migration.Error()), fixIt, problem.Error))
	}
	for _, left := range f.leftAsIs {
		out = append(out, setupProblem(said.T("left as it was when converting what an earlier version left: "+left), fixIt, problem.Error))
	}
	for _, p := range f.secrets {
		out = append(out, problem.Problem{What: p.What, Fix: p.Fix, Severity: problem.Error})
	}
	for _, kept := range f.setAside {
		out = append(out, problem.Problem{What: said.T(kept), Fix: said.T("repair it and put it back while the daemon is stopped, or delete it"), Severity: problem.Error})
	}
	return out
}

func (n *dataFolder) Key() string { return n.Name() }
