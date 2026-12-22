package engine

import (
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type dataFolder struct {
	kindless
	refused error
	reading atomic.Pointer[folderReading]
	unfiled atomic.Pointer[map[string]string]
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

func (g *graph) filed(hook string, err error) effect {
	if n := g.dataFolder(); n.filed(hook, err) {
		return changed(n)
	}
	return changed()
}

func (n *dataFolder) filed(hook string, err error) (moved bool) {
	unfiled := map[string]string{}
	if was := n.unfiled.Load(); was != nil {
		unfiled = maps.Clone(*was)
	}
	why, had := unfiled[hook]
	if err == nil {
		if !had {
			return false
		}
		delete(unfiled, hook)
	} else {
		logf("%s: could not save run history: %v", hook, err)
		if had && why == innermost(err) {
			return false
		}
		unfiled[hook] = innermost(err)
	}
	n.unfiled.Store(&unfiled)
	return true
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

func (n *dataFolder) unfiledProblems() []problem.Problem {
	unfiled := n.unfiled.Load()
	if unfiled == nil {
		return nil
	}
	hooks := map[string][]string{}
	for hook, why := range *unfiled {
		hooks[why] = append(hooks[why], hook)
	}
	var out []problem.Problem
	for _, why := range slices.Sorted(maps.Keys(hooks)) {
		slices.Sort(hooks[why])
		out = append(out, problem.Problem{What: said.T("the run history of " + words.And(hooks[why]) + " can't be saved: " + why), Severity: problem.Error})
	}
	return out
}

func (n *dataFolder) Verdict() statustree.Verdict {
	out := n.unfiledProblems()
	if n.refused != nil {
		out = append(out, problem.Problem{What: said.TextOf(n.refused), Fix: said.T("run the version that converted it, or a later one (`", said.Cmd("update"), "` installs the latest release)"), Severity: problem.Error})
	}
	f := n.reading.Load()
	if f == nil {
		return statustree.Verdict{Problems: out}
	}
	fixIt := fixAndRestart()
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
	return statustree.Verdict{Problems: out}
}

func fixAndRestart() said.Text {
	return said.T("fix what it says, then restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`")
}

func (n *dataFolder) Key() string { return n.Name() }
