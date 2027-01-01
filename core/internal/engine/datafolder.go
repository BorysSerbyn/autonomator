package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const readAgain = time.Minute

const watchingMyFiles = "watch the installations"

var myFilesChanged = sequencer.Event{Stream: watchingMyFiles, Type: watch.FilesChanged}

type dataFolder struct {
	leafOfTheApp
	tending
	reading   value[folderReading]
	files     value[filesOnDisk]
	untaken   untakenStates
	partsLeft value[[]string]
	newer     value[error]
	converted value[conversion]
	canGoOn   value[bool]
	looker    *Sensor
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
	for _, k := range kindsOfThings {
		if k.folder == nil {
			continue
		}
		in := k.folder(g.app.Layout)
		names, err := history.Hooks(in)
		if err != nil {
			logf("what's in %s can't be read: %v", in, err)
		}
		for _, name := range names {
			parts = append(parts, k.prefix+name)
		}
	}
	n.partsLeft.Store(&parts)
}

func (is filesOnDisk) whole() bool { return is.things != nil && len(is.unread) == 0 }

func lookAtFiles(_ context.Context, a *App, by sequencer.Fired) (ownChange[*dataFolder], error) {
	was := a.graph.dataFolder().onDisk()
	is, err := a.Layout.look(was, a.graph.untaken.all())
	if err != nil {
		by.Again(readAgain)
	}
	if held := a.graph.dataFolder().converted.Load(); held != nil && held.waitsToSee() && len(is.unread) == 0 {
		return func(n *dataFolder) error { return n.canGoOn.holds(true) }, nil
	}
	if evaluating.Same(was, is) {
		return nil, err
	}
	return func(n *dataFolder) error {
		if is.whole() {
			_ = n.untaken.holds(n.stillUntaken())
			n.partsLeft.Store(nil)
		}
		were, wasWhole := n.versions(), n.onDisk().whole()
		n.files.Store(&is)
		if !wasWhole && is.whole() {
			n.g.writer.says(change{partOf(n.Key(), readWholeAgain), whoeverNamesIt})
		}
		for key, version := range n.versions() {
			if were[key] != version {
				n.g.writer.says(change{partOf(n.Key(), theFileOf+key), whoeverNamesIt})
			}
		}
		return nil
	}, err
}

const (
	theFileOf      = "the file of "
	readWholeAgain = "read whole again"
)

type seenOnDisk interface {
	statustree.Node
	isOnDisk() (version string, looked bool)
}

type versionSeen struct {
	version string
	looked  bool
}

func (n *dataFolder) versions() map[string]versionSeen {
	is := map[string]versionSeen{}
	for of := range all[seenOnDisk](n.g) {
		version, looked := of.isOnDisk()
		is[of.Key()] = versionSeen{version, looked}
	}
	return is
}

func (n *dataFolder) isAsItWasSeen() bool {
	was, held := n.files.Load(), n.converted.Load()
	if was == nil || held != nil && held.waitsToSee() {
		return false
	}
	is, err := n.g.app.Layout.look(*was, n.untaken.all())
	return err == nil && evaluating.Same(*was, is)
}

func (n *dataFolder) stillUntaken() atomicfile.States {
	left := maps.Clone(n.untaken.all())
	maps.DeleteFunc(left, func(key string, _ json.RawMessage) bool {
		_, taken := n.g.exists.At(key).(savedThing)
		return taken
	})
	return left
}

func (l Layout) look(was filesOnDisk, untaken atomicfile.States) (filesOnDisk, error) {
	config, err := programs.OnDisk(l.Config())
	if err != nil {
		config = was.config
	}
	is, errs := filesOnDisk{config: config, things: map[string]string{}}, []error{err}
	for _, s := range fileStores {
		names, err := l.namesIn(s, func() bool { return len(keyedIn(s, maps.Keys(was.things))) > 0 || hadAFile(s, untaken) })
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

func (l Layout) namesIn(s fileStore, hadSome func() bool) ([]string, error) {
	names, err := s.names(l)
	if _, trusted := s.(Store); !trusted || err != nil {
		return names, err
	}
	if _, missing := os.Stat(s.folder(l)); errors.Is(missing, fs.ErrNotExist) && hadSome() {
		return nil, fmt.Errorf("the folder %s isn't there: put it back, or make an empty one if you deleted what it had", s.folder(l))
	}
	return names, nil
}

func hadAFile(s fileStore, saved atomicfile.States) bool {
	return slices.ContainsFunc(keyedIn(s, maps.Keys(saved)), func(name string) bool {
		is, err := atomicfile.Load[savedInstallation](saved, s.key(name))
		return err == nil && is.Trust != nil && is.FileGone == nil
	})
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
	return version, version != "" || n.looked(s)
}

func (n *dataFolder) looked(s fileStore) bool {
	is := n.onDisk()
	return is.things != nil && !slices.Contains(is.unread, s.key(""))
}

func (n *dataFolder) has(key string) bool { return n.onDisk().things[key] != "" }

func (n *dataFolder) storesHaving(like fileStore, name string) []fileStore {
	is := n.onDisk().things
	return slices.DeleteFunc(namesakes(like), func(s fileStore) bool { return is[s.key(name)] == "" })
}

func (n *dataFolder) Implies() desired.Says {
	names := slices.AppendSeq(slices.Collect(maps.Keys(n.untaken.all())), maps.Keys(n.onDisk().things))
	for key := range n.onDisk().things {
		kind, name, _ := strings.Cut(key, ":")
		for _, too := range whatComesTo(kind + ":") {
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
	setAside []string
	secrets  []problem.Problem
}

func (*dataFolder) Name() string { return "data folder" }

func (g *graph) dataFolder() *dataFolder { return known(g, &dataFolder{}) }

func dataFolderJudged(newer *error, converted *conversion, f *folderReading, hooks hooksGo) statustree.Verdict {
	return hooks.shownIn(statustree.Verdict{Problems: slices.Concat(newerProblems(newer), converted.problems(), f.problems())})
}

type conversion struct {
	failed   error
	leftAsIs []string
}

type notSeen struct{ error }

func (c *conversion) waitsToSee() bool { return errors.As(c.failed, new(notSeen)) }

func (g *graph) startsFrom(is conversion) {
	_ = g.sequencer.OnceBuilt(context.Background())
	_ = g.writer.apply(&changeOf[*dataFolder]{g.dataFolder(), func(n *dataFolder) error { return n.converted.holds(is) }})
}

func (c *conversion) problems() (out []problem.Problem) {
	if c == nil {
		return nil
	}
	if c.failed != nil {
		fix, then := fixAndRestart(), "Fix that, then restart "+product.Name+"."
		if c.waitsToSee() {
			fix, then = said.T("fix what it says, and it goes on by itself within a minute"), "Fix that, and it goes on by itself within a minute."
		}
		out = append(out, setupProblem(said.T("the data folder can't be converted: "+c.failed.Error()), fix, problem.Error,
			problem.Step{Title: "The data folder can't be converted", Detail: words.Capitalize(c.failed.Error()) + ". " + then}))
	}
	for _, left := range c.leftAsIs {
		out = append(out, setupProblem(said.T("left as it was when converting what an earlier version left: "+left), fixAndRestart(), problem.Error,
			problem.Step{Title: "Something of an earlier version wasn't converted", Detail: words.Capitalize(left) + ". Fix that, then restart " + product.Name + "."}))
	}
	return out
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
