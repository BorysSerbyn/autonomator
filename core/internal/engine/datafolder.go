package engine

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const readAgain = time.Minute

type dataFolder struct {
	leafOfTheApp
	tending
	refused error
	reading value[folderReading]
	files   value[filesOnDisk]
	newer   value[error]
	looker  *Sensor
}

type filesOnDisk struct {
	config string
	things map[string]string
}

func lookAtFiles(_ context.Context, a *App, j dispatch.Job) (ownChange[*dataFolder], error) {
	was := a.graph.dataFolder().onDisk()
	is, err := a.Layout.look(was)
	if err != nil {
		j.Again(readAgain)
	}
	if same(was, is) {
		return nil, err
	}
	return func(n *dataFolder) error { return n.files.holds(is) }, err
}

func (l Layout) look(was filesOnDisk) (filesOnDisk, error) {
	config, err := programs.OnDisk(l.Config())
	if err != nil {
		config = was.config
	}
	is, errs := filesOnDisk{config: config, things: map[string]string{}}, []error{err}
	for _, s := range fileStores {
		names, err := s.names(l)
		if err != nil {
			names, errs = keyedIn(s, maps.Keys(was.things)), append(errs, fmt.Errorf("%s: %w", s.Name(), err))
		}
		onDisk := s.onDisk(l)
		for _, name := range names {
			key := s.key(name)
			there, err := onDisk(name)
			if err != nil {
				there, errs = was.things[key], append(errs, fmt.Errorf("%s: %w", s.Name(), err))
			}
			if there != "" {
				is.things[key] = there
			}
		}
	}
	return is, errors.Join(errs...)
}

func keyedIn(s fileStore, keys iter.Seq[string]) (names []string) {
	for key := range keys {
		if name, ok := strings.CutPrefix(key, s.key("")); ok {
			names = append(names, name)
		}
	}
	return names
}

func (n *dataFolder) onDisk() filesOnDisk {
	if is := n.files.Load(); is != nil {
		return *is
	}
	return filesOnDisk{}
}

func (n *dataFolder) versionOf(s fileStore, name string) (version string, looked bool) {
	is := n.onDisk().things
	if version = is[s.key(name)]; version != "" {
		for _, other := range n.storesHaving(s, name) {
			if other != s {
				version += "\n" + other.Name() + " " + is[other.key(name)]
			}
		}
	}
	return version, is != nil
}

func (n *dataFolder) storesHaving(like fileStore, name string) []fileStore {
	is := n.onDisk().things
	return slices.DeleteFunc(namesakes(like), func(s fileStore) bool { return is[s.key(name)] == "" })
}

func (n *dataFolder) Implies() []statustree.Node { return thingsNamed(maps.Keys(n.onDisk().things)) }

func thingsNamed(keys iter.Seq[string]) (named []statustree.Node) {
	for _, s := range fileStores {
		for _, name := range keyedIn(s, keys) {
			named = append(named, s.node(name))
		}
	}
	return named
}

type folderReading struct {
	migration error
	leftAsIs  []string
	setAside  []string
	secrets   []problem.Problem
}

func (*dataFolder) Name() string { return "data folder" }

func (g *graph) dataFolder() *dataFolder { return known(g, &dataFolder{}) }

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

func fixAndRestart() said.Text { return said.T("fix what it says, then ", restartTheDaemon()) }

func restartTheDaemon() said.Text {
	return said.T("restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`")
}

func readConvertedBy(_ context.Context, a *App, _ dispatch.Job) (ownChange[*dataFolder], error) {
	newer := a.Layout.migratedByNewer()
	return func(n *dataFolder) error {
		if newer == nil {
			n.newer.Store(nil)
			return nil
		}
		return n.newer.holds(newer)
	}, nil
}

func (n *dataFolder) convertedByNewer() bool { return n.newer.Load() != nil }

func (n *dataFolder) stopForTheNewer(a *App) task {
	newer := n.newer.Load()
	if newer == nil {
		return task{}
	}
	return task{do: func(context.Context) error { a.graph.stopsFor(*newer); return nil }}
}

func (n *dataFolder) Key() string { return n.Name() }
