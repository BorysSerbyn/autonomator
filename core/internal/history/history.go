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
		return file{}, fmt.Errorf("%w: %s", errNoRun, id)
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
		return nil, fmt.Errorf("no such automation: %s", hook)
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

func readDir(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

func Reserve(dir, hook string, started time.Time) (string, error) {
	if !names.Valid(hook) {
		return "", fmt.Errorf("no such automation: %s", hook)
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
	if err := read(dir, id, &e); err != nil {
		return nil, err
	}
	e.Health = e.Outcome.Health()
	return &e, nil
}

func read(dir, id string, v any) error {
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
	if err := read(dir, id, &s); err != nil {
		return Summary{}, err
	}
	if r := s.Result; r != nil {
		s.ToolCalls, s.CostUSD, s.Backend = r.ToolCalls, r.CostUSD, cmp.Or(r.Backend, s.Backend)
	}
	s.Health, s.Reason = s.Outcome.Health(), words.Clip(s.Reason, words.LineCap)
	return s.Summary, nil
}

func Scan(dir, hook string, from time.Time, visit func(Summary)) error {
	files, err := index(dir, hook, from)
	errs := []error{err}
	for _, f := range files {
		s, err := summary(dir, f.id)
		switch {
		case err == nil:
			visit(s)
		case !errors.Is(err, errNoRun):
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func Recorded(dir, hook, occurrence string, from time.Time) (found bool, err error) {
	err = Scan(dir, hook, from, func(s Summary) { found = found || s.Occurrence == occurrence })
	return found, err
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
	if err == nil && before != "" {
		var after file
		if after, err = named(before); err == nil {
			cut, _ := slices.BinarySearchFunc(files, after, order)
			files = files[:cut]
		}
	}
	for i := len(files) - 1; i >= 0 && err == nil; i-- {
		if f.Limit > 0 && len(page.Runs) == f.Limit {
			page.More, page.Next = true, page.Runs[f.Limit-1].ID
			break
		}
		if s, err := summary(dir, files[i].id); err == nil {
			page.Runs = append(page.Runs, s)
		}
	}
	return page, err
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
				errs = append(errs, os.Remove(path(dir, f.id)))
			}
		}
	}
	return errors.Join(errs...)
}
