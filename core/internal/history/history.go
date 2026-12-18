package history

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	utcStamp   = "2006-01-02T150405.999999999Z"
	localStamp = "2006-01-02T150405"
	ext        = ".json"
)

type file struct {
	at   time.Time
	hook string
	id   string
}

func order(a, b file) int { return cmp.Or(a.at.Compare(b.at), strings.Compare(a.id, b.id)) }

func RunID(hook string, started time.Time) string { return idAt(hook, started.Truncate(time.Second)) }

func idAt(hook string, at time.Time) string { return hook + "/" + at.UTC().Format(utcStamp) }

func named(id string) (file, error) {
	hook, name, _ := strings.Cut(id, "/")
	at, err := time.Parse(utcStamp, name)
	if err != nil {
		at, err = time.ParseInLocation(localStamp, name, time.Local)
	}
	if err != nil || !names.Valid(hook) {
		return file{}, said.Errorf("run id %q: want <%s>/<started>, e.g. standup/2026-11-19T172022Z", id, said.NounOf(""))
	}
	return file{at, hook, id}, nil
}

func path(dir, id string) string { return filepath.Join(dir, filepath.FromSlash(id)+ext) }

func index(dir, hook string, from time.Time) ([]file, error) {
	hooks := []string{hook}
	if hook == "" {
		hooks = nil
		dirs, err := readDir(dir)
		if err != nil {
			return nil, err
		}
		for _, d := range dirs {
			if d.IsDir() {
				hooks = append(hooks, d.Name())
			}
		}
	} else if !names.Valid(hook) {
		return nil, noneNamed(hook)
	}
	var files []file
	for _, h := range hooks {
		entries, err := readDir(filepath.Join(dir, h))
		if err != nil {
			return nil, err
		}
		for _, n := range entries {
			name, isJSON := strings.CutSuffix(n.Name(), ext)
			if f, err := named(h + "/" + name); isJSON && err == nil && !f.at.Before(from.Truncate(time.Second)) {
				files = append(files, f)
			}
		}
	}
	slices.SortFunc(files, order)
	return files, nil
}

func noneNamed(hook string) error { return said.Errorf("no %s is named %q", said.NounOf(""), hook) }

func readDir(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

func Reserve(dir, hook string, started time.Time) (string, error) {
	if !names.Valid(hook) {
		return "", noneNamed(hook)
	}
	if err := os.MkdirAll(filepath.Join(dir, hook), 0o700); err != nil {
		return "", err
	}
	for at := started.Truncate(time.Second); ; at = at.Add(1) {
		f, err := os.OpenFile(path(dir, idAt(hook, at)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			return idAt(hook, at), f.Close()
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
}

func Save(dir string, e Entry) error {
	var err error
	if e.ID == "" {
		e.ID, err = Reserve(dir, e.Hook, e.StartedAt)
	} else if f, bad := named(e.ID); bad != nil || f.hook != e.Hook {
		err = fmt.Errorf("%s isn't a run of %s", e.ID, e.Hook)
	}
	if err != nil {
		return err
	}
	e.Events, e.EventsNotKept = newest(e.Events)
	return atomicfile.WriteJSON(path(dir, e.ID), e)
}

var errNoRun = errors.New("no such run")

func Get(dir, id string) (*Entry, error) {
	var e Entry
	if err := read(dir, id, &e, &e.Run); err != nil {
		return nil, err
	}
	return &e, nil
}

func read(dir, id string, v any, run *runstatus.Run) error {
	if _, err := named(id); err != nil {
		return err
	}
	b, err := os.ReadFile(path(dir, id))
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(b) == 0 {
		return fmt.Errorf("%w: %s", errNoRun, id)
	}
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if err != nil {
		return fmt.Errorf("run %s can't be read: %w", id, err)
	}
	run.ID, run.Health, run.Reason = id, run.Outcome.Health(), words.Clip(run.Reason, words.LineCap)
	return nil
}

func summary(dir, id string) (Summary, error) {
	var s struct {
		Summary
		Result *struct {
			ToolCalls int     `json:"toolCalls"`
			CostUSD   float64 `json:"costUsd"`
			Backend   string  `json:"backend"`
		} `json:"result"`
	}
	if err := read(dir, id, &s, &s.Run); err != nil {
		return Summary{}, err
	}
	if r := s.Result; r != nil {
		s.ToolCalls, s.CostUSD, s.Backend = r.ToolCalls, r.CostUSD, cmp.Or(r.Backend, s.Backend)
	}
	return s.Summary, nil
}

func Scan(dir, hook string, from time.Time, visit func(Summary)) error {
	files, listed := index(dir, hook, from)
	errs := []error{listed}
	for _, f := range files {
		s, err := summary(dir, f.id)
		switch {
		case err == nil && !s.StartedAt.Before(from):
			visit(s)
		case err != nil && !errors.Is(err, errNoRun):
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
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
	files, err := index(dir, f.Hook, f.Since)
	if err != nil {
		return page, err
	}
	if before != "" {
		var at file
		if at, err = named(before); err != nil {
			return page, err
		}
		cut, _ := slices.BinarySearchFunc(files, at, order)
		files = files[:cut]
	}
	for _, file := range slices.Backward(files) {
		s, unread := summary(dir, file.id)
		switch {
		case unread != nil || s.StartedAt.Before(f.Since):
		case f.Limit > 0 && len(page.Runs) == f.Limit:
			page.More, page.Next = true, page.Runs[f.Limit-1].ID
			return page, nil
		default:
			page.Runs = append(page.Runs, s)
		}
	}
	return page, nil
}

type Retention struct {
	Before      time.Time
	Most        int
	CatchUpFrom func(hook string) time.Time
}

func Prune(dir string, r Retention) error {
	files, err := index(dir, "", time.Time{})
	byHook := map[string][]file{}
	for _, f := range files {
		byHook[f.hook] = append(byHook[f.hook], f)
	}
	errs := []error{err}
	for hook, files := range byHook {
		window := r.CatchUpFrom(hook)
		for i, f := range files {
			if (f.at.Before(r.Before) || i < len(files)-r.Most) && (window.IsZero() || f.at.Before(window)) {
				if err := os.Remove(path(dir, f.id)); !errors.Is(err, fs.ErrNotExist) {
					errs = append(errs, err)
				}
			}
		}
	}
	return errors.Join(errs...)
}
