package engine

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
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
	version    int
	unwritable string
	aside      datasets.Aside
	look       *datasets.Look
}

func (is datasetFiles) Same(as datasetFiles) bool {
	return is.look.Same(as.look) && is.in == as.in && is.readFor == as.readFor && is.version == as.version && is.unwritable == as.unwritable && is.aside == as.aside
}

func (n *Dataset) goesBy(version int) *datasets.Definition {
	file, letInBy := evaluating.Now(n.file), n.letInBy.Load()
	switch {
	case file.unusable != nil || file.unread:
		return nil
	case version == 0 || version == file.def.Version:
		return &file.def.Definition
	case letInBy != nil && letInBy.Version == version:
		return letInBy
	}
	return nil
}

func (n *Dataset) lastVersion() int {
	if by := n.letInBy.Load(); by != nil {
		return by.Version
	}
	return 0
}

func (n *Dataset) checkFiles(ctx context.Context, _ *App, _ dispatch.Job) (ownChange[*Dataset], error) {
	is := datasetFiles{in: n.folder()}
	if file := evaluating.Now(n.file); file.unusable == nil && !file.unread {
		is.readFor = file.def.Source()
	}
	if was := n.files.Load(); was != nil {
		is.look = was.look
	}
	version, err := is.in.Version(n.lastVersion())
	if err == nil {
		err = is.in.Writable(version)
	}
	is.version = version
	if err != nil {
		is.unwritable = err.Error()
	}
	by := n.goesBy(version)
	aside, unlisted := is.in.WhatsSetAside(ctx, by)
	is.aside = aside
	var unread error
	if by != nil && is.look.IsDue(*by, looksEvery) {
		is.look, unread = is.in.LookThrough(ctx, *by, is.look)
	}
	return func(n *Dataset) error {
		if by != nil && unread == nil && is.look.AllFits(*by) {
			n.letInBy.Store(by)
		}
		return n.files.holds(is)
	}, errors.Join(unlisted, unread)
}

type datasetStands struct {
	inTheWay *problem.Problem
	unlooked bool
}

func (is *datasetFiles) standsWith(def datasets.Definition, letInBy *datasets.Definition) datasetStands {
	switch {
	case is.readFor != def.Source():
		return datasetStands{unlooked: true}
	case is.version != 0 && is.version < def.Version && def.Migrate != "":
		return datasetStands{inTheWay: &problem.Problem{Severity: problem.Attention, Quiet: true,
			What: said.T(fmt.Sprintf("is converting what's in it from version %d to %d, and can be used once that's done", is.version, def.Version))}}
	case is.version != 0 && is.version != def.Version:
		return datasetStands{inTheWay: is.ofAnotherVersion(def)}
	case letInBy != nil && letInBy.SameRules(def):
		return datasetStands{}
	case is.look != nil && is.look.By.SameRules(def) && len(is.look.Unfit) > 0:
		return datasetStands{inTheWay: is.dontFit(is.look.Unfit)}
	}
	return datasetStands{unlooked: true}
}

func (is *datasetFiles) ofAnotherVersion(def datasets.Definition) *problem.Problem {
	fix := fmt.Sprintf("put its version %d back", is.version)
	if is.version < def.Version {
		fix += fmt.Sprintf(", or give version %d a `migrate` script that converts them", def.Version)
	}
	return &problem.Problem{Severity: problem.Error, Fix: said.T(fix),
		What: said.T(fmt.Sprintf("is version %d, but what's in it is version %d, and nothing converts it", def.Version, is.version))}
}

func (is *datasetFiles) dontFit(unfit []datasets.Unfit) *problem.Problem {
	return &problem.Problem{Severity: problem.Error,
		What: said.T("holds " + filesThatDontFit(len(unfit), unfit[0].Why)),
		Fix:  said.T("put back the rules they were written by; or give the new ones the next version, with a `migrate` script that converts them; or move what doesn't belong out of " + string(is.in))}
}

func filesThatDontFit(files int, why string) string {
	switch {
	case files == 1:
		return "a file that doesn't fit: " + why
	case files >= datasets.AtOnce:
		return strconv.Itoa(files) + " files or more that don't fit, such as this one: " + why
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
	return &problem.Problem{Severity: problem.Error, What: said.T("set aside " + filesThatDontFit(is.aside.Files, is.aside.Why)),
		Fix: said.T("write back what's worth keeping, corrected (`", said.Cmd("datasets", "files", "write", name, "<file>", "--from", "<path>"), "`), then empty "+is.aside.In)}
}

func (n *Dataset) convertFix() said.Text {
	return said.T("correct its `migrate` script, or put the earlier version back: `", said.Cmd("datasets", "update", n.name, "--from", "<folder>/"+datasets.File), "`")
}

func (n *Dataset) converts(*App) task {
	is := n.files.Load()
	if is == nil || is.version == 0 {
		return task{}
	}
	def, by := evaluating.Now(n.file), n.goesBy(is.version)
	if def.unusable != nil || def.unread || is.readFor != def.def.Source() || is.version >= def.def.Version || def.def.Migrate == "" || by != nil && !is.look.AllFits(*by) {
		return task{}
	}
	to := def.def
	return task{request: programs.ChecksumText(fmt.Sprint(is.version, is.in.LastCopy(is.version), to.Checksum, to.Source())), do: func(ctx context.Context) error {
		within, cancel := context.WithTimeoutCause(ctx, ConvertsWithin, fmt.Errorf("it didn't finish within %s", settings.DurationText(ConvertsWithin)))
		defer cancel()
		c, err := is.in.Convert(within, is.version, by, to.Definition)
		if err == nil {
			defer c.Discard()
			err = n.moves(func() error {
				if now := evaluating.Now(n.file); now.unusable != nil || !evaluating.Same(now.def, to) {
					return errors.New("its " + datasets.File + " changed meanwhile")
				}
				if err := c.TakeEffect(ctx); err != nil {
					return err
				}
				return is.in.PutAway(ctx, is.version)
			})
		}
		if ctx.Err() != nil {
			return nil
		}
		_ = n.g.run(ctx, n.checker)
		return err
	}}
}

func (n *Dataset) moves(files func() error) error {
	n.moving.Lock()
	defer n.moving.Unlock()
	return files()
}

func (n *Dataset) deletesWhatsOverdue(*App) task {
	return tidies(n, func(l *datasets.Look) []datasets.Found { return l.Overdue }, func(_ context.Context, in datasets.Folder, is datasets.Found) error { return in.DeleteOverdue(is) })
}

func (n *Dataset) setsAsideWhatDoesntFit(*App) task {
	return tidies(n, func(l *datasets.Look) []datasets.Unfit {
		if by := n.letInBy.Load(); by == nil || !by.SameRules(l.By) {
			return nil
		}
		return l.Unfit
	}, func(_ context.Context, in datasets.Folder, is datasets.Unfit) error { return in.SetAside(is) })
}

func (n *Dataset) putsAwayOtherVersions(*App) task {
	return tidies(n, func(l *datasets.Look) []int {
		if def := evaluating.Now(n.file).def; def == nil || def.Version < l.By.Version {
			return nil
		}
		return l.Others
	}, func(ctx context.Context, in datasets.Folder, other int) error {
		if current, err := in.Version(n.lastVersion()); err != nil || current == other {
			return err
		}
		return in.PutAway(ctx, other)
	})
}

func tidies[F any](n *Dataset, which func(*datasets.Look) []F, tidy func(context.Context, datasets.Folder, F) error) task {
	is := n.files.Load()
	if is == nil || is.look == nil {
		return task{}
	}
	files := which(is.look)
	if len(files) == 0 {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		var failed error
		for _, file := range files {
			if by := n.goesBy(is.version); ctx.Err() != nil || by == nil || by.Source() != is.look.By.Source() {
				break
			}
			if err := n.moves(func() error { return tidy(ctx, is.in, file) }); err != nil && failed == nil {
				failed = err
			}
		}
		_ = n.g.run(ctx, n.checker)
		return failed
	}}
}
