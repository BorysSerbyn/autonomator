package history

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func RunID(hook string, started time.Time) string { return hook + "/" + archive.Stamp(started) }

func Runs(dir, hook string, keep archive.Keep[Entry]) (*archive.Archive[Entry], error) {
	if !names.Valid(hook) {
		return archive.InMemory(keep), noneNamed(hook)
	}
	return archive.Open(filepath.Join(dir, hook), keep)
}

func noneNamed(hook string) error { return said.Errorf("no %s is named %q", said.NounOf(""), hook) }

func Hooks(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var hooks []string
	for _, e := range entries {
		if e.IsDir() && names.Valid(e.Name()) {
			hooks = append(hooks, e.Name())
		}
	}
	return hooks, err
}

func Split(id string) (hook, filed string, err error) {
	hook, filed, _ = strings.Cut(id, "/")
	if _, err := archive.Stamped(filed); err != nil || !names.Valid(hook) {
		return "", "", said.Errorf("run id %q: want <%s>/<started>, e.g. standup/2026-11-19T172022Z", id, said.NounOf(""))
	}
	return hook, filed, nil
}

var errNoRun = errors.New("no such run")

func Get(dir, id string) (*Entry, error) {
	hook, _, err := Split(id)
	if err != nil {
		return nil, err
	}
	runs, err := Runs(dir, hook, archive.Keep[Entry]{})
	if err != nil {
		return nil, err
	}
	return Read(runs, id)
}

func Read(runs *archive.Archive[Entry], id string) (*Entry, error) {
	_, filed, err := Split(id)
	if err != nil {
		return nil, err
	}
	e, err := runs.Get(filed)
	switch {
	case errors.Is(err, archive.ErrNone):
		return nil, fmt.Errorf("%w: %s", errNoRun, id)
	case err != nil:
		return nil, err
	}
	e = e.shown()
	return &e, nil
}

type Filter struct {
	Hook  string
	Since time.Time
	Limit int
}

type RunsPage struct {
	Runs []Summary `json:"runs"`
	More bool      `json:"more"`
	Next string    `json:"next,omitempty"`
}

func (p *RunsPage) Qualify(of func(*string)) {
	for i := range p.Runs {
		of(&p.Runs[i].ID)
		of(&p.Runs[i].Hook)
		p.Runs[i].Folder = ""
	}
	if p.Next != "" {
		of(&p.Next)
	}
}

func List(dir string, f Filter) ([]Summary, error) {
	p, err := ListPage(dir, f, "")
	return p.Runs, err
}

func ListPage(dir string, f Filter, before string) (RunsPage, error) {
	page := RunsPage{Runs: []Summary{}}
	filed, err := filedSince(dir, f)
	if err != nil {
		return page, err
	}
	if before != "" {
		_, id, err := Split(before)
		if err != nil {
			return page, err
		}
		at, _ := archive.Stamped(id)
		cut, _ := slices.BinarySearchFunc(filed, runFiled{id: before, at: at}, runFiled.order)
		filed = filed[:cut]
	}
	for _, r := range slices.Backward(filed) {
		_, id, _ := strings.Cut(r.id, "/")
		e, unread := r.runs.Get(id)
		switch {
		case unread != nil || e.StartedAt.Before(f.Since):
		case f.Limit > 0 && len(page.Runs) == f.Limit:
			page.More, page.Next = true, page.Runs[f.Limit-1].ID
			return page, nil
		default:
			page.Runs = append(page.Runs, e.shown().summary())
		}
	}
	return page, nil
}

func filedSince(dir string, f Filter) ([]runFiled, error) {
	hooks := []string{f.Hook}
	var err error
	if f.Hook == "" {
		hooks, err = Hooks(dir)
	}
	var filed []runFiled
	for _, hook := range hooks {
		runs, err := Runs(dir, hook, archive.Keep[Entry]{})
		if err != nil {
			return nil, err
		}
		listed, err := runs.Listed()
		if err != nil {
			return nil, err
		}
		for _, l := range listed {
			if !l.At.Before(f.Since.Truncate(time.Second)) {
				filed = append(filed, runFiled{hook + "/" + l.ID, l.At, runs})
			}
		}
	}
	slices.SortFunc(filed, runFiled.order)
	return filed, err
}

type runFiled struct {
	id   string
	at   time.Time
	runs *archive.Archive[Entry]
}

func (r runFiled) order(o runFiled) int {
	return cmp.Or(r.at.Compare(o.at), strings.Compare(r.id, o.id))
}

type Retention struct {
	Before      time.Time
	Most        int
	CatchUpFrom time.Time
}

func Pruned(runs *archive.Archive[Entry], r Retention) ([]string, error) {
	listed, err := runs.Listed()
	var drops []string
	for i, f := range listed {
		if (f.At.Before(r.Before) || i < len(listed)-r.Most) && (r.CatchUpFrom.IsZero() || f.At.Before(r.CatchUpFrom)) {
			drops = append(drops, f.ID)
		}
	}
	return drops, err
}
