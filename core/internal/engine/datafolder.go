package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type dataFolder struct {
	leafOfTheApp
	elements
	g       *graph
	refused error
	reading atomic.Pointer[folderReading]
	files   atomic.Pointer[filesOnDisk]
	checker *Hook
	looker  *Hook
}

func (n *dataFolder) joined(g *graph) { n.g = g }

type filesOnDisk struct {
	config string
	things map[string]map[string]string
}

func lookAtFiles(_ context.Context, a *App, _ dispatch.Due) (ownChange[*dataFolder], error) {
	was := a.graph.dataFolder().onDisk()
	is, err := a.Layout.look(was)
	if same(was, is) {
		return nil, err
	}
	return func(n *dataFolder) (bool, error) { return holds(&n.files, is), nil }, err
}

func (l Layout) look(was filesOnDisk) (filesOnDisk, error) {
	is := filesOnDisk{config: configOnDisk(l.Config()), things: map[string]map[string]string{}}
	var errs []error
	for _, s := range stores {
		had := was.things[s.Name()]
		names, err := s.names(l)
		if err != nil {
			is.things[s.Name()], errs = had, append(errs, fmt.Errorf("%s: %w", s.Name(), err))
			continue
		}
		have := map[string]string{}
		for _, name := range names {
			there, err := s.onDisk(l, name)
			if err != nil {
				there, errs = had[name], append(errs, fmt.Errorf("%s: %w", s.Name(), err))
			}
			if there != "" {
				have[name] = there
			}
		}
		is.things[s.Name()] = have
	}
	return is, errors.Join(errs...)
}

func configOnDisk(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	return templates.TextHash(string(raw))
}

func (n *dataFolder) onDisk() filesOnDisk {
	if is := n.files.Load(); is != nil {
		return *is
	}
	return filesOnDisk{}
}

func (n *dataFolder) versionOf(s Store, name string) (version string, looked bool) {
	is := n.onDisk()
	if version = is.things[s.Name()][name]; version != "" {
		for _, other := range n.storesHaving(name) {
			if other != s {
				version += "\n" + other.Name() + " " + is.things[other.Name()][name]
			}
		}
	}
	return version, is.things != nil
}

func (n *dataFolder) storesHaving(name string) []Store {
	is := n.onDisk()
	return slices.DeleteFunc(slices.Clone(stores), func(s Store) bool { return is.things[s.Name()][name] == "" })
}

func (n *dataFolder) Implies() []statustree.Node {
	var out []statustree.Node
	is := n.onDisk()
	saved := n.g.savedState()
	for _, s := range stores {
		for name := range is.things[s.Name()] {
			out = append(out, s.node(name))
		}
		for _, key := range saved {
			if name, ok := strings.CutPrefix(key, s.key("")); ok {
				out = append(out, s.node(name))
			}
		}
	}
	return out
}

type folderReading struct {
	migration error
	leftAsIs  []string
	setAside  []string
	secrets   []problem.Problem
}

func (*dataFolder) Name() string { return "data folder" }

func (g *graph) dataFolder() *dataFolder {
	n, _ := known(g, &dataFolder{})
	return n
}

func (n *dataFolder) Verdict() statustree.Verdict {
	var out []problem.Problem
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
