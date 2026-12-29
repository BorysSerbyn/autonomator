package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const readAgain = time.Minute

type dataFolder struct {
	leafOfTheApp
	tending
	reading           value[folderReading]
	files             value[filesOnDisk]
	untaken           untakenStates
	partsLeft         value[[]string]
	newer             value[error]
	looker, versioner *Sensor
}

type filesOnDisk struct {
	config string
	things map[string]string
	unread []string
}

func (n *dataFolder) joined(g *graph) {
	n.tending.joined(g)
	n.untaken = g.untaken
	n.untaken.toldBy(partOf(n.Key(), "untaken"), g.writer.says)
	var parts []string
	for key, in := range keepsAFolderOfItsOwn {
		names, err := history.Hooks(in(g.app.Layout))
		if err != nil {
			logf("what's in %s can't be read: %v", in(g.app.Layout), err)
		}
		for _, name := range names {
			parts = append(parts, key+name)
		}
	}
	n.partsLeft.Store(&parts)
}

func (is filesOnDisk) whole() bool { return is.things != nil && len(is.unread) == 0 }

func lookAtFiles(_ context.Context, a *App, j dispatch.Job) (ownChange[*dataFolder], error) {
	was := a.graph.dataFolder().onDisk()
	is, err := a.Layout.look(was)
	if err != nil {
		j.Again(readAgain)
	}
	if evaluating.Same(was, is) {
		return nil, err
	}
	return func(n *dataFolder) error {
		if is.whole() {
			_ = n.untaken.holds(n.stillUntaken())
			n.partsLeft.Store(nil)
		}
		return n.files.holds(is)
	}, err
}

func (n *dataFolder) stillUntaken() atomicfile.States {
	left := maps.Clone(n.untaken.all())
	maps.DeleteFunc(left, func(key string, _ json.RawMessage) bool {
		_, taken := n.g.exists.At(key).(savedThing)
		return taken
	})
	return left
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
			is.unread = append(is.unread, s.key(""))
		}
		onDisk := s.onDisk(l)
		for _, name := range names {
			key := s.key(name)
			there, err := onDisk(name)
			if err != nil {
				there, errs = cmp.Or(was.things[key], "unreadable: "+err.Error()), append(errs, fmt.Errorf("%s: %w", s.Name(), err))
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
	return version, version != "" || is != nil && !slices.Contains(n.onDisk().unread, s.key(""))
}

func (n *dataFolder) has(key string) bool { return n.onDisk().things[key] != "" }

func (n *dataFolder) storesHaving(like fileStore, name string) []fileStore {
	is := n.onDisk().things
	return slices.DeleteFunc(namesakes(like), func(s fileStore) bool { return is[s.key(name)] == "" })
}

var (
	aFileAsksForToo      map[string][]string
	keepsAFolderOfItsOwn map[string]func(Layout) string
)

func (n *dataFolder) Implies() desired.Says {
	names := slices.AppendSeq(slices.Collect(maps.Keys(n.untaken.all())), maps.Keys(n.onDisk().things))
	for key := range n.onDisk().things {
		kind, name, _ := strings.Cut(key, ":")
		for _, too := range aFileAsksForToo[kind+":"] {
			names = append(names, too+name)
		}
	}
	if left := n.partsLeft.Load(); left != nil {
		names = append(names, *left...)
	}
	slices.Sort(names)
	return desired.Says{Implies: slices.Compact(names)}
}

type folderReading struct {
	migration error
	leftAsIs  []string
	setAside  []string
	secrets   []problem.Problem
}

func (*dataFolder) Name() string { return "data folder" }

func (g *graph) dataFolder() *dataFolder { return known(g, &dataFolder{}) }

func dataFolderJudged(newer *error, f *folderReading, hooks hooksGo) statustree.Verdict {
	return hooks.shownIn(statustree.Verdict{Problems: append(newerProblems(newer), f.problems()...)})
}

func newerProblems(newer *error) (out []problem.Problem) {
	if newer != nil {
		out = append(out, problem.Problem{What: said.TextOf(*newer), Fix: said.T("run the version that converted it, or a later one (`", said.Cmd("update"), "` installs the latest release)"), Severity: problem.Error})
	}
	return out
}

func (f *folderReading) problems() (out []problem.Problem) {
	if f == nil {
		return nil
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
	return out
}

func fixAndRestart() said.Text { return said.T("fix what it says, then ", restartTheDaemon()) }

func (n *dataFolder) Key() string { return n.Name() }
