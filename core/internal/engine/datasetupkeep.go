package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const (
	looksEvery     = 5 * time.Minute
	looksWithin    = 10 * time.Minute
	ConvertsWithin = time.Hour
	tidiesAgain    = 5 * time.Minute
)

type datasetFiles struct {
	in         datasets.Folder
	readFor    string
	held       *datasets.Held
	unwritable string
	aside      datasets.Aside
	look       *datasets.Look
}

func (is datasetFiles) Same(as datasetFiles) bool {
	return is.look.Same(as.look) && is.held.Same(as.held) && is.in == as.in && is.readFor == as.readFor && is.unwritable == as.unwritable && is.aside == as.aside
}

func rulesToLookBy(file fileSays[datasetDefinition], held *datasets.Held) *datasets.Definition {
	switch {
	case file.unusable != nil || file.unread || held == nil:
		return nil
	case held.Version == file.def.Version:
		return &file.def.Definition
	}
	return held.Rules
}

func (n *Dataset) checkFiles(ctx context.Context, _ *App, _ sequencer.Fired) (ownChange[*Dataset], error) {
	is, file := datasetFiles{in: n.folder()}, evaluating.Now(n.file)
	writesTo := 1
	if file.unusable == nil && !file.unread {
		is.readFor, writesTo = file.def.Source(), file.def.Version
	}
	if was := n.files.Load(); was != nil {
		is.look = was.look
	}
	held, err := is.in.Held()
	if is.held = held; held != nil {
		writesTo = held.Version
	}
	if err = cmp.Or(err, is.in.Writable(writesTo)); err != nil {
		is.unwritable = err.Error()
	}
	by := rulesToLookBy(file, held)
	aside, unlisted := is.in.WhatsSetAside(ctx, by)
	is.aside = aside
	var unread error
	if by != nil && is.look.IsDue(*by, looksEvery) {
		is.look, unread = is.in.LookThrough(ctx, *held, *by, is.look)
	}
	return func(w state.Write, n *Dataset) error { return n.files.Holds(w, is) }, errors.Join(unlisted, unread)
}

func (is *datasetFiles) keepsItFromUse(def datasets.Definition) (why *problem.Problem, unlooked bool) {
	switch held := is.held; {
	case is.readFor != def.Source() || held == nil || held.Version != def.Version && held.Empty:
		return nil, true
	case held.Version < def.Version && def.Migrate != "":
		return &problem.Problem{Severity: problem.Error, Quiet: true,
			What: said.T(fmt.Sprintf("is converting what's in it from version %d to %d, and can be used once that's done", held.Version, def.Version))}, false
	case held.Version != def.Version:
		return is.ofAnotherVersion(def), false
	case held.Fits(def):
		return nil, false
	case is.look != nil && is.look.By.SameRules(def) && is.look.Unfit > 0:
		return is.dontFit(), false
	}
	return nil, true
}

func (is *datasetFiles) ofAnotherVersion(def datasets.Definition) *problem.Problem {
	fix := fmt.Sprintf("put its version %d back", is.held.Version)
	if is.held.Version < def.Version {
		fix += fmt.Sprintf(", or give version %d a `migrate` script that converts them", def.Version)
	} else {
		fix += fmt.Sprintf("; or, to go back to version %d as it was, move v%d out of %s", def.Version, is.held.Version, is.in)
	}
	return &problem.Problem{Severity: problem.Error, Fix: said.T(fix),
		What: said.T(fmt.Sprintf("is version %d, but what's in it is version %d, and nothing converts it", def.Version, is.held.Version))}
}

func (is *datasetFiles) dontFit() *problem.Problem {
	return &problem.Problem{Severity: problem.Error,
		What: said.T("holds " + filesThatDontFit(is.look.Unfit, is.look.Why)),
		Fix:  said.T("put back the rules they were written by; or give the new ones the next version, with a `migrate` script that converts them; or move what doesn't belong out of " + string(is.in))}
}

func filesThatDontFit(files int, why string) string {
	if files == 1 {
		return "a file that doesn't fit: " + why
	}
	return strconv.Itoa(files) + " files that don't fit, such as this one: " + why
}

func (is *datasetFiles) cantBeWritten() *problem.Problem {
	if is.unwritable == "" {
		return nil
	}
	return &problem.Problem{Severity: problem.Error, What: said.T("can't be written to: " + is.unwritable), Fix: said.T("let the app write there")}
}

func (is *datasetFiles) setAside(name string) *problem.Problem {
	if is.aside.Files == 0 {
		return nil
	}
	return &problem.Problem{Severity: problem.Attention, What: said.T("set aside " + filesThatDontFit(is.aside.Files, is.aside.Why)),
		Fix: said.T("write back what's worth keeping, corrected (`", said.Cmd("datasets", "files", "write", name, "<file>", "--from", "<path>"), "`), then empty "+is.aside.In)}
}

func (n *Dataset) convertFix() said.Text {
	return said.T("correct its `migrate` script, or put the earlier version back: `", said.Cmd("datasets", "update", n.name, "--from", "<folder>/"+datasets.File), "`")
}

func (n *Dataset) converts(*App) toOutside {
	is, file := n.files.Load(), evaluating.Now(n.file)
	if !is.readBy(file) || is.held == nil || is.held.Empty || is.held.Version >= file.def.Version || file.def.Migrate == "" {
		return toOutside{}
	}
	if is.held.Rules != nil && !is.look.AllFits(*is.held.Rules) {
		return toOutside{}
	}
	from, to := is.held.Version, file.def
	return doing(func(ctx context.Context) error {
		if held, err := is.in.Held(); err != nil || held == nil || held.Version != from {
			return err
		}
		within, cancel := context.WithTimeoutCause(ctx, ConvertsWithin, fmt.Errorf("it didn't finish within %s", settings.DurationText(ConvertsWithin)))
		defer cancel()
		c, err := is.in.Convert(within, from, to.Definition)
		if err == nil {
			defer c.Discard()
			err = n.moves(func() error {
				if !n.stillSays(to) {
					return errors.New("its " + datasets.File + " changed meanwhile")
				}
				return c.TakeEffect()
			})
		}
		if ctx.Err() != nil {
			return nil
		}
		return err
	}).onceFor(programs.ChecksumText(fmt.Sprint(from, is.held.ConvertedAt.UnixNano(), to.Checksum, to.Source())))
}

func (n *Dataset) isToBeLookedAt() bool {
	isWorkedOn := n.converts(nil).job != nil || n.tidies(nil).job != nil
	return !isChecked(n) || isWorkedOn && !n.tendedBy().anActuatorFailed()
}

func (is *datasetFiles) readBy(file fileSays[datasetDefinition]) bool {
	return is != nil && file.unusable == nil && !file.unread && is.readFor == file.def.Source()
}

func (n *Dataset) stillSays(def *datasetDefinition) bool {
	now := evaluating.Now(n.file)
	return now.unusable == nil && evaluating.Same(now.def, def)
}

func (n *Dataset) moves(files func() error) error {
	n.moving.Lock()
	defer n.moving.Unlock()
	return files()
}

func (n *Dataset) tidies(*App) toOutside {
	is, file := n.files.Load(), evaluating.Now(n.file)
	if !is.readBy(file) || is.unwritable != "" {
		return toOutside{}
	}
	def, needsRules := file.def, is.held.NeedsRules(file.def.Definition, is.look)
	var moves []datasets.Move
	if by := rulesToLookBy(file, is.held); by != nil && is.look != nil && is.look.By.Source() == by.Source() {
		moves = is.look.Moves
	}
	if !needsRules && len(moves) == 0 {
		return toOutside{}
	}
	return doing(func(ctx context.Context) error {
		var failed error
		if needsRules {
			failed = n.moves(func() error {
				if !n.stillSays(def) {
					return nil
				}
				return is.in.WriteRules(def.Definition)
			})
		}
		for _, m := range moves {
			if ctx.Err() != nil || !n.stillSays(def) {
				break
			}
			failed = cmp.Or(failed, n.moves(func() error { return is.in.MakeMove(m, is.held.Version) }))
		}
		return failed
	})
}
