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
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func stamp(started time.Time) string {
	if started.Nanosecond() == 0 {
		return started.Format("2006-01-02T150405")
	}
	return started.Format("2006-01-02T150405.000000000")
}

func RunID(hook string, started time.Time) string {
	return hook + "/" + stamp(started)
}

type Entry struct {
	runstatus.Run
	Inputs  map[string]any        `json:"inputs,omitempty" desc:"Inputs it ran with (e.g. today, since): what the run covered."`
	Result  *llm.Result           `json:"result,omitempty" desc:"Result is the agent's result, for a prompt's runs that got as far as\nthe model."`
	Program *programs.Execution   `json:"program,omitempty" desc:"Program is how a program's run went, for runs that got as far as\nstarting it."`
	Events  []occurrence.Observed `json:"events,omitempty" desc:"Events are what a run on events was for: the event (a batch: the\nevents) its stream printed, or the sample it was run with."`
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
	return atomicfile.WriteJSON(filepath.Join(dir, hook, started+".json"), e)
}

type Filter struct {
	Hook  string
	Since time.Time
	Limit int
}

func List(dir string, f Filter) ([]Summary, error) {
	pattern := filepath.Join(dir, "*", "*.json")
	if f.Hook != "" {
		if !plainName(f.Hook) {
			return nil, said.Errorf("no %s is named %q", said.NounOf(""), f.Hook)
		}
		pattern = filepath.Join(dir, f.Hook, "*.json")
	}
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var out []Summary
	for _, p := range paths {
		if !f.Since.IsZero() && startedBefore(p, f.Since.Add(-Day)) {
			continue
		}
		e, err := read(p)
		if errors.Is(err, errReserved) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !f.Since.IsZero() && e.StartedAt.Before(f.Since) {
			continue
		}
		s := e.Summary()
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.After(out[j].StartedAt)
		}
		return out[i].ID > out[j].ID
	})
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

type RunsPage struct {
	Runs []Summary `json:"runs"`
	More bool      `json:"more"`
	Next string    `json:"next,omitempty"`
}

func ListPage(dir string, f Filter, before string) (RunsPage, error) {
	limit := f.Limit
	f.Limit = 0
	all, err := List(dir, f)
	if err != nil {
		return RunsPage{}, err
	}
	if before != "" {
		i := slices.IndexFunc(all, func(s Summary) bool { return s.ID == before })
		if i < 0 {
			if hook, _, _ := strings.Cut(before, "/"); f.Hook != "" && hook != f.Hook {
				return RunsPage{}, fmt.Errorf("%s is a run of %s, not of %s", before, hook, f.Hook)
			}
			return RunsPage{}, fmt.Errorf("%w: %s", ErrNotFound, before)
		}
		all = all[i+1:]
	}
	p := RunsPage{Runs: all}
	if p.Runs == nil {
		p.Runs = []Summary{}
	}
	if limit > 0 && len(all) > limit {
		p.Runs, p.More, p.Next = all[:limit], true, all[limit-1].ID
	}
	return p, nil
}

var ErrNotFound = errors.New("no such run")

func Get(dir, id string) (*Entry, error) {
	hook, started, ok := strings.Cut(id, "/")
	if !ok || !plainName(hook) || !plainName(started) {
		return nil, said.Errorf("run id %q: want <%s>/<started>, e.g. standup/2026-11-19T092022", id, said.NounOf(""))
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

func Prune(dir string, cutoff time.Time) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		if info, err := d.Info(); err == nil && info.ModTime().Before(cutoff) {
			return os.Remove(path)
		}
		return nil
	})
}

const Day = 24 * time.Hour

func startedBefore(path string, t time.Time) bool {
	base := filepath.Base(path)
	if len(base) < len("2006-01-02T150405") {
		return false
	}
	started, err := time.ParseInLocation("2006-01-02T150405", base[:len("2006-01-02T150405")], time.Local)
	return err == nil && started.Before(t)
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
	ID         string
	At         time.Time
	StartedAt  time.Time
	Occurrence string
	Outcome    runstatus.Outcome
	Reason     string
	ReasonSays said.Text
}

func readBrief(path string, b []byte) (Brief, error) {
	if len(b) == 0 {
		return Brief{}, errReserved
	}
	var e struct {
		ID, Occurrence, Reason string
		ReasonSays             said.Text
		For                    *time.Time
		StartedAt              time.Time
		Outcome                runstatus.Outcome
	}
	if err := json.Unmarshal(b, &e); err != nil {
		return Brief{}, fmt.Errorf("%s: %w", path, err)
	}
	r := Brief{ID: e.ID, At: e.StartedAt, StartedAt: e.StartedAt, Occurrence: e.Occurrence, Outcome: e.Outcome, Reason: e.Reason, ReasonSays: e.ReasonSays}
	if e.For != nil {
		r.At = *e.For
	}
	return r, nil
}

func Scan(dir, hook string, since time.Time, visit func(Brief)) error {
	if !plainName(hook) {
		return said.Errorf("no %s is named %q", said.NounOf(""), hook)
	}
	paths, err := filepath.Glob(filepath.Join(dir, hook, "*.json"))
	if err != nil {
		return err
	}
	key := filepath.Join(dir, hook)
	known, read := ended.of(key), map[string]Brief{}
	defer func() { ended.set(key, read) }()
	for _, p := range paths {
		if startedBefore(p, since.Add(-Day)) {
			continue
		}
		r, ok := known[p]
		if !ok {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if r, err = readBrief(p, b); errors.Is(err, errReserved) {
				continue
			} else if err != nil {
				return err
			}
		}
		if r.Outcome != "" && r.Outcome != runstatus.OutcomeRunning && r.Outcome != runstatus.OutcomeQueued {
			read[p] = r
		}
		if !r.StartedAt.Before(since) {
			visit(r)
		}
	}
	return nil
}

var ended = briefs{m: map[string]map[string]Brief{}}

type briefs struct {
	mu sync.Mutex
	m  map[string]map[string]Brief
}

func (b *briefs) of(key string) map[string]Brief {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.m[key]
}

func (b *briefs) set(key string, read map[string]Brief) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.m[key] = read
}

type Outcomes struct {
	Closed map[string]bool
	Latest map[string]Brief
}

func ReadOutcomes(dir, hook string, since time.Time, dismissed map[string]time.Time) (Outcomes, error) {
	o := Outcomes{Closed: map[string]bool{}, Latest: map[string]Brief{}}
	for occ := range dismissed {
		o.Closed[occ] = true
	}
	err := Scan(dir, hook, since, func(r Brief) {
		switch l, seen := o.Latest[r.Occurrence]; {
		case r.Outcome == runstatus.OutcomeSuccess:
			o.Closed[r.Occurrence] = true
		case !seen || r.StartedAt.After(l.StartedAt):
			o.Latest[r.Occurrence] = r
		}
	})
	maps.DeleteFunc(o.Latest, func(occ string, _ Brief) bool { return o.Closed[occ] })
	return o, err
}

func (o Outcomes) Gap(occ occurrence.Expected) (runstatus.Gap, bool) {
	key := occ.Key()
	if o.Closed[key] {
		return runstatus.Gap{}, false
	}
	g := runstatus.Gap{Occurrence: key, At: occ.At(), Origin: occ.Stored()}
	if r, ok := o.Latest[key]; ok {
		g.Outcome, g.Reason, g.ReasonSays, g.Run = r.Outcome, r.Reason, r.ReasonSays, r.ID
	} else if occ.Origin() == occurrence.OnEvent {
		g.Outcome, g.Reason = runstatus.OutcomeMissed, "not run"
	} else {
		g.Reason = "not run yet"
	}
	g.Health = g.Outcome.Health()
	return g, true
}

func Gaps(dir, hook string, since time.Time, dismissed map[string]time.Time) ([]runstatus.Gap, error) {
	o, err := ReadOutcomes(dir, hook, since, dismissed)
	if err != nil {
		return nil, err
	}
	gaps := []runstatus.Gap{}
	for occ, r := range o.Latest {
		if !r.At.Before(since) {
			gaps = append(gaps, runstatus.Gap{Occurrence: occ, At: r.At, Origin: occurrence.OnEvent, Outcome: r.Outcome, Reason: r.Reason, ReasonSays: r.ReasonSays, Run: r.ID, Health: r.Outcome.Health()})
		}
	}
	slices.SortFunc(gaps, func(x, y runstatus.Gap) int {
		return cmp.Or(x.At.Compare(y.At), strings.Compare(x.Occurrence, y.Occurrence))
	})
	return gaps[max(0, len(gaps)-runstatus.MaxGaps):], nil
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
