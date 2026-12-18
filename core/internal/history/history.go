package history

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const stampLayout = "2006-01-02T150405"

func stamp(started time.Time) string {
	started = started.UTC()
	if started.Nanosecond() == 0 {
		return started.Format(stampLayout) + "Z"
	}
	return started.Format(stampLayout+".000000000") + "Z"
}

func startOf(name string) (time.Time, bool) {
	in := time.Local
	if utc, ok := strings.CutSuffix(name, "Z"); ok {
		name, in = utc, time.UTC
	}
	t, err := time.ParseInLocation(stampLayout, name, in)
	return t, err == nil
}

func RunID(hook string, started time.Time) string {
	return hook + "/" + stamp(started)
}

type Entry struct {
	runstatus.Run
	Inputs        map[string]any        `json:"inputs,omitempty" desc:"Inputs it ran with (e.g. today, since): what the run covered."`
	Result        *llm.Result           `json:"result,omitempty" desc:"Result is the agent's result, for a prompt's runs that got as far as\nthe model."`
	Program       *programs.Execution   `json:"program,omitempty" desc:"Program is how a program's run went, for runs that got as far as\nstarting it."`
	Events        []occurrence.Observed `json:"events,omitempty" desc:"Events are what a run on events was for: the event (a batch: the\nevents) its stream printed, or the sample it was run with; a batch's\nnewest, up to EventsCap of them."`
	EventsNotKept int                   `json:"eventsNotKept,omitempty" desc:"EventsNotKept is how many of a batch's oldest events weren't kept, past EventsCap."`
}

const EventsCap = 256 << 10

func (e *Entry) capEvents() {
	size := 0
	for i := len(e.Events) - 1; i >= 0; i-- {
		b, _ := json.Marshal(e.Events[i])
		if size += len(b); size > EventsCap && i < len(e.Events)-1 {
			e.EventsNotKept += i + 1
			e.Events = e.Events[i+1:]
			return
		}
	}
}

type Summary struct {
	runstatus.Run
	ToolCalls int     `json:"toolCalls,omitempty"`
	CostUSD   float64 `json:"costUsd,omitempty" desc:"CostUSD is the run's cost at API list prices: runs on Anthropic's API only (a Claude\nplan's runs have no cost)."`
}

func (e *Entry) Summary() Summary {
	s := Summary{Run: e.Run}
	if r := e.Result; r != nil {
		s.ToolCalls, s.CostUSD, s.Backend = r.ToolCalls, r.CostUSD, r.Backend
	}
	return s
}

func Reserve(dir, hook string, started time.Time) (string, error) {
	if !plainName(hook) {
		return "", said.Errorf("no %s is named %q", said.NounOf(""), hook)
	}
	if err := os.MkdirAll(filepath.Join(dir, hook), 0o700); err != nil {
		return "", err
	}
	for t := started; ; t = t.Add(time.Nanosecond) {
		f, err := os.OpenFile(filepath.Join(dir, hook, stamp(t)+".json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return RunID(hook, t), f.Close()
	}
}

func Save(dir string, e Entry) error {
	if e.ID == "" {
		id, err := Reserve(dir, e.Hook, e.StartedAt)
		if err != nil {
			return err
		}
		e.ID = id
	}
	hook, started, ok := strings.Cut(e.ID, "/")
	if !ok || hook != e.Hook || !plainName(started) {
		return fmt.Errorf("run id %q isn't a run of %s", e.ID, e.Hook)
	}
	e.capEvents()
	return atomicfile.WriteJSON(filepath.Join(dir, hook, started+".json"), e)
}

type Filter struct {
	Hook  string
	Since time.Time
	Limit int
}

func List(dir string, f Filter) ([]Summary, error) {
	p, err := ListPage(dir, f, "")
	return p.Runs, err
}

type RunsPage struct {
	Runs []Summary `json:"runs"`
	More bool      `json:"more"`
	Next string    `json:"next,omitempty"`
}

func ListPage(dir string, f Filter, before string) (RunsPage, error) {
	files, err := runFiles(dir, f.Hook)
	if err != nil {
		return RunsPage{}, err
	}
	if before != "" {
		i := slices.IndexFunc(files, func(r runFile) bool { return r.id() == before })
		if i < 0 {
			if hook, _, _ := strings.Cut(before, "/"); f.Hook != "" && hook != f.Hook {
				return RunsPage{}, fmt.Errorf("%s is a run of %s, not of %s", before, hook, f.Hook)
			}
			return RunsPage{}, fmt.Errorf("%w: %s", ErrNotFound, before)
		}
		files = files[i+1:]
	}
	p := RunsPage{Runs: []Summary{}}
	for _, r := range files {
		if r.started.Before(f.Since) {
			break
		}
		if f.Limit > 0 && len(p.Runs) == f.Limit {
			p.More, p.Next = true, p.Runs[len(p.Runs)-1].ID
			break
		}
		e, err := read(r.path(dir))
		if errors.Is(err, errReserved) {
			continue
		}
		if err != nil {
			return RunsPage{}, err
		}
		p.Runs = append(p.Runs, e.Summary())
	}
	return p, nil
}

type runFile struct {
	hook, name string
	started    time.Time
}

func (r runFile) id() string { return r.hook + "/" + r.name }

func (r runFile) path(dir string) string { return filepath.Join(dir, r.hook, r.name+".json") }

func runFiles(dir, hook string) ([]runFile, error) {
	hooks := []string{hook}
	if hook == "" {
		var err error
		if hooks, err = names(dir); err != nil {
			return nil, err
		}
	} else if !plainName(hook) {
		return nil, said.Errorf("no %s is named %q", said.NounOf(""), hook)
	}
	var out []runFile
	for _, h := range hooks {
		files, err := os.ReadDir(filepath.Join(dir, h))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, f := range files {
			name, ok := strings.CutSuffix(f.Name(), ".json")
			if started, valid := startOf(name); ok && valid && f.Type().IsRegular() {
				out = append(out, runFile{hook: h, name: name, started: started})
			}
		}
	}
	slices.SortFunc(out, func(a, b runFile) int {
		return cmp.Or(b.started.Compare(a.started), strings.Compare(b.name, a.name), strings.Compare(b.hook, a.hook))
	})
	return out, nil
}

func names(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var hooks []string
	for _, e := range entries {
		if e.IsDir() {
			hooks = append(hooks, e.Name())
		}
	}
	return hooks, err
}

var ErrNotFound = errors.New("no such run")

func Get(dir, id string) (*Entry, error) {
	hook, started, ok := strings.Cut(id, "/")
	if !ok || !plainName(hook) || !plainName(started) {
		return nil, said.Errorf("run id %q: want <%s>/<started>, e.g. standup/2026-11-19T172022Z", id, said.NounOf(""))
	}
	e, err := read(filepath.Join(dir, hook, started+".json"))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errReserved) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return e, err
}

func plainName(s string) bool {
	return s != "" && !strings.ContainsAny(s, `/\*?[]`) && !strings.Contains(s, "..")
}

func (e *Entry) Public() *Entry {
	p := &Entry{Run: e.Run}
	p.SessionID, p.Folder, p.Backend, p.Deadline, p.QueuedAt, p.Dismissed = "", "", "", nil, nil, false
	if r := e.Result; r != nil {
		p.Result = &llm.Result{Text: r.Text, Outcome: r.Outcome, Reason: r.Reason, DryRun: r.DryRun, Writes: []llm.Write{}}
	}
	if x := e.Program; x != nil {
		p.Program = &programs.Execution{ExitCode: x.ExitCode, Summary: x.Summary, DryRun: x.DryRun}
	}
	return p
}

type Retention struct {
	Before      time.Time
	Most        int
	CatchUpFrom func(hook string) time.Time
}

func Prune(dir string, r Retention) error {
	hooks, err := names(dir)
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		files, err := runFiles(dir, hook)
		if err != nil {
			return err
		}
		from := r.CatchUpFrom(hook)
		for i, f := range files {
			if !from.IsZero() && !f.started.Before(from) || i < r.Most && !f.started.Before(r.Before) {
				continue
			}
			if err := os.Remove(f.path(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

var errReserved = errors.New("reserved for a run not recorded yet")

func read(path string) (*Entry, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r, err := readBrief(path, b)
	if err != nil {
		return nil, err
	}
	var e Entry
	if err := json.Unmarshal(b, &e); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	e.ID, e.Occurrence, e.Outcome, e.Reason, e.ReasonSays = r.ID, r.Occurrence, r.Outcome, r.Reason, r.ReasonSays
	e.Health = e.Outcome.Health()
	if e.Result != nil && e.Result.Writes == nil {
		e.Result.Writes = []llm.Write{}
	}
	return &e, nil
}

type Brief struct {
	runstatus.Run
	CostUSD float64
}

func readBrief(path string, b []byte) (Brief, error) {
	if len(b) == 0 {
		return Brief{}, errReserved
	}
	var e struct {
		runstatus.Run
		Result *struct {
			CostUSD float64
			Backend string
		}
	}
	if err := json.Unmarshal(b, &e); err != nil {
		return Brief{}, fmt.Errorf("%s: %w", path, err)
	}
	r := Brief{Run: e.Run}
	r.Reason = words.Clip(r.Reason, words.LineCap)
	if e.Result != nil {
		r.CostUSD, r.Backend = e.Result.CostUSD, cmp.Or(e.Result.Backend, e.Backend)
	}
	return r, nil
}

func Scan(dir, hook string, since time.Time, visit func(Brief)) error {
	files, err := runFiles(dir, hook)
	if err != nil {
		return err
	}
	var first error
	for _, f := range slices.Backward(files) {
		if f.started.Before(since) {
			continue
		}
		b, err := os.ReadFile(f.path(dir))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var r Brief
		if err == nil {
			r, err = readBrief(f.path(dir), b)
		}
		switch {
		case errors.Is(err, errReserved):
		case err != nil:
			first = cmp.Or(first, err)
		case !r.StartedAt.Before(since):
			visit(r)
		}
	}
	return first
}

func Dismissed(path string) (map[string]time.Time, error) {
	dismissed := map[string]time.Time{}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return dismissed, nil
	}
	if err != nil {
		return nil, err
	}
	return dismissed, json.Unmarshal(b, &dismissed)
}

func Dismiss(path string, occurrences []string, now, keep time.Time) error {
	dismissed, err := Dismissed(path)
	if err != nil {
		return err
	}
	maps.DeleteFunc(dismissed, func(_ string, at time.Time) bool { return at.Before(keep) })
	for _, occ := range occurrences {
		dismissed[occ] = now
	}
	return atomicfile.WriteJSON(path, dismissed)
}

func Recorded(dir, name, occurrence string, since time.Time) (bool, error) {
	found := false
	err := Scan(dir, name, since, func(r Brief) { found = found || r.Occurrence == occurrence })
	return found, err
}

func Backfilled(path string) ([]time.Time, error) {
	var at []time.Time
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return at, json.Unmarshal(b, &at)
}

func SetBackfilled(path string, at []time.Time) error {
	slices.SortFunc(at, time.Time.Compare)
	at = slices.CompactFunc(at, time.Time.Equal)
	if len(at) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return atomicfile.WriteJSON(path, at)
}

func (e *Entry) Qualify(of func(*string)) {
	of(&e.ID)
	of(&e.Hook)
	e.Folder = ""
}

func (p *RunsPage) Qualify(of func(*string)) {
	for i := range p.Runs {
		of(&p.Runs[i].ID)
		of(&p.Runs[i].Hook)
		p.Runs[i].Folder = ""
	}
	of(&p.Next)
}
