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

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

func stamp(started time.Time) string {
	if started.Nanosecond() == 0 {
		return started.Format("2006-01-02T150405")
	}
	return started.Format("2006-01-02T150405.000000000")
}

func RunID(routine string, started time.Time) string {
	return routine + "/" + stamp(started)
}

type Entry struct {
	ID         string              `json:"id" desc:"ID is \"<routine>/<started>\", e.g. \"standup/2026-11-19T092022\"."`
	Routine    string              `json:"routine"`
	Kind       string              `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is the routine's kind: program for a program; absent for an LLM\nroutine (llm)."`
	Trigger    string              `json:"trigger" desc:"Trigger is what started the run: \"schedule\", \"manual\", \"backfill\" (a\nroutine's catch-up, as of its occurrence's time) or (a hook's) \"event\"."`
	TriggerID  string              `json:"triggerId,omitempty" desc:"TriggerID identifies the occurrence, e.g. \"schedule:2026-11-19T09:20:00\"."`
	For        *time.Time          `json:"for,omitempty" desc:"For is the time the run is for: the time on its schedule, the occurrence a\ncatch-up ran, or the start of a manual run. Its inputs (today, since) follow it."`
	Occurrence string              `json:"occurrence,omitempty" desc:"Occurrence is the one time it was due that the record is about: a\nroutine's For (occurrence.Key), a hook's event (<watcher>:<event ID>,\nits batch's latest). Records written before occurrences get it from\nFor (or StartedAt) and their events when read."`
	Dismissed  bool                `json:"dismissed,omitempty" desc:"Dismissed is true, when it's shown, for a run whose occurrence I\ndismissed; never kept."`
	SessionID  string              `json:"sessionId,omitempty" desc:"SessionID is the run's saved agent CLI session, if it kept one."`
	Folder     string              `json:"folder,omitempty" desc:"Folder is the folder the run worked in (where its session resumes\nfrom), unless it was an empty temporary one."`
	StartedAt  time.Time           `json:"startedAt"`
	FinishedAt *time.Time          `json:"finishedAt,omitempty"`
	Outcome    runstatus.Outcome   `json:"outcome" desc:"Outcome and Reason are the run's result, as recorded in run status."`
	Reason     string              `json:"reason,omitempty"`
	Inputs     map[string]any      `json:"inputs,omitempty" desc:"Inputs the routine ran with (e.g. today, since): what the run covered."`
	Result     *llm.Result         `json:"result,omitempty" desc:"Result is the agent's result, for an LLM routine's runs that got as\nfar as the model."`
	Program    *programs.Execution `json:"program,omitempty" desc:"Program is how a program's run went, for runs that got as far as\nstarting it."`
	Hook       bool                `json:"hook,omitempty" desc:"Hook is true for a hook's run."`
	Events     []watchers.Event    `json:"events,omitempty" desc:"Events are what a hook's run was for: the event (a batch: the events)\nits watcher printed, or the sample it was fired with."`
	Error      string              `json:"error,omitempty" desc:"Error is how records written before outcomes were recorded said a run failed."`
}

type Summary struct {
	ID         string            `json:"id"`
	Routine    string            `json:"routine"`
	Kind       string            `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is the routine's kind: program for a program; absent for an LLM\nroutine (llm)."`
	Hook       bool              `json:"hook,omitempty" desc:"Hook is true for a hook's run."`
	Trigger    string            `json:"trigger"`
	For        *time.Time        `json:"for,omitempty"`
	Occurrence string            `json:"occurrence,omitempty"`
	Dismissed  bool              `json:"dismissed,omitempty"`
	SessionID  string            `json:"sessionId,omitempty"`
	Folder     string            `json:"folder,omitempty"`
	StartedAt  time.Time         `json:"startedAt"`
	FinishedAt *time.Time        `json:"finishedAt,omitempty"`
	Outcome    runstatus.Outcome `json:"outcome"`
	Reason     string            `json:"reason,omitempty"`
	ToolCalls  int               `json:"toolCalls,omitempty"`
	Backend    string            `json:"backend,omitempty" desc:"Backend is what ran it (an llm.backend value), when it got as far as the model."`
	CostUSD    float64           `json:"costUsd,omitempty" desc:"CostUSD is the run's cost at API list prices: runs on Anthropic's API only (a Claude\nplan's runs have no cost)."`
}

func sameOccurrence(occ string) string {
	if t, err := time.Parse(time.RFC3339, occ); err == nil {
		return occurrence.Key(t)
	}
	return occ
}

func EventOccurrence(evs []watchers.Event) string {
	if len(evs) == 0 {
		return ""
	}
	last := evs[len(evs)-1]
	return occurrence.EventKey(last.Watcher, last.ID)
}

func Reserve(dir, routine string, started time.Time) (string, error) {
	if !plainName(routine) {
		return "", fmt.Errorf("no routine or hook is named %q", routine)
	}
	if err := os.MkdirAll(filepath.Join(dir, routine), 0o700); err != nil {
		return "", err
	}
	for t := started; ; t = t.Add(time.Nanosecond) {
		f, err := os.OpenFile(filepath.Join(dir, routine, stamp(t)+".json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return RunID(routine, t), f.Close()
	}
}

func Save(dir string, e Entry) error {
	if e.ID == "" {
		id, err := Reserve(dir, e.Routine, e.StartedAt)
		if err != nil {
			return err
		}
		e.ID = id
	}
	routine, started, ok := strings.Cut(e.ID, "/")
	if !ok || routine != e.Routine || !plainName(started) {
		return fmt.Errorf("run id %q isn't a run of %s", e.ID, e.Routine)
	}
	return atomicfile.WriteJSON(filepath.Join(dir, routine, started+".json"), e)
}

type Filter struct {
	Routine string
	Since   time.Time
	Limit   int
}

func List(dir string, f Filter) ([]Summary, error) {
	pattern := filepath.Join(dir, "*", "*.json")
	if f.Routine != "" {
		if !plainName(f.Routine) {
			return nil, fmt.Errorf("no routine or hook is named %q", f.Routine)
		}
		pattern = filepath.Join(dir, f.Routine, "*.json")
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
		s := Summary{
			ID: e.ID, Routine: e.Routine, Kind: e.Kind, Hook: e.Hook, Trigger: e.Trigger, For: e.For, Occurrence: e.Occurrence, SessionID: e.SessionID, Folder: e.Folder, StartedAt: e.StartedAt,
			FinishedAt: e.FinishedAt, Outcome: e.Outcome, Reason: e.Reason,
		}
		if e.Result != nil {
			s.ToolCalls, s.CostUSD, s.Backend = e.Result.ToolCalls, e.Result.CostUSD, e.Result.Backend
		}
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
			if routine, _, _ := strings.Cut(before, "/"); f.Routine != "" && routine != f.Routine {
				return RunsPage{}, fmt.Errorf("%s is a run of %s, not of %s", before, routine, f.Routine)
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
	routine, started, ok := strings.Cut(id, "/")
	if !ok || !plainName(routine) || !plainName(started) {
		return nil, fmt.Errorf("run id %q: want <routine>/<started>, e.g. standup/2026-11-19T092022", id)
	}
	e, err := read(filepath.Join(dir, routine, started+".json"))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errReserved) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return e, err
}

func plainName(s string) bool {
	return s != "" && !strings.ContainsAny(s, `/\*?[]`) && !strings.Contains(s, "..")
}

func (e *Entry) Public() *Entry {
	p := &Entry{
		ID: e.ID, Routine: e.Routine, Kind: e.Kind, Trigger: e.Trigger, TriggerID: e.TriggerID, For: e.For, Occurrence: e.Occurrence,
		StartedAt: e.StartedAt, FinishedAt: e.FinishedAt, Outcome: e.Outcome, Reason: e.Reason, Hook: e.Hook,
	}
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
	e.ID, e.Occurrence, e.Outcome, e.Reason = r.ID, r.Occurrence, r.Outcome, r.Reason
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
}

func readBrief(path string, b []byte) (Brief, error) {
	if len(b) == 0 {
		return Brief{}, errReserved
	}
	var e struct {
		ID, Routine, Occurrence, Reason, Error string
		For                                    *time.Time
		StartedAt                              time.Time
		Outcome                                runstatus.Outcome
		Events                                 []watchers.Event
	}
	if err := json.Unmarshal(b, &e); err != nil {
		return Brief{}, fmt.Errorf("%s: %w", path, err)
	}
	r := Brief{ID: e.ID, At: e.StartedAt, StartedAt: e.StartedAt, Occurrence: e.Occurrence, Outcome: e.Outcome, Reason: e.Reason}
	if r.ID == "" {
		r.ID = e.Routine + "/" + strings.TrimSuffix(filepath.Base(path), ".json")
	}
	if e.For != nil {
		r.At = *e.For
	}
	switch {
	case r.Occurrence != "":
	case len(e.Events) > 0:
		r.Occurrence = EventOccurrence(e.Events)
	default:
		r.Occurrence = occurrence.Key(r.At)
	}
	r.Occurrence = sameOccurrence(r.Occurrence)
	if r.Outcome == "" {
		switch {
		case strings.Contains(e.Error, "needs re-authentication"):
			r.Outcome, r.Reason = runstatus.OutcomeNeedsReauth, e.Error
		case e.Error != "":
			r.Outcome, r.Reason = runstatus.OutcomeFailed, e.Error
		default:
			r.Outcome = runstatus.OutcomeSuccess
		}
	}
	return r, nil
}

func Scan(dir, routine string, since time.Time, visit func(Brief)) error {
	if !plainName(routine) {
		return fmt.Errorf("no routine or hook is named %q", routine)
	}
	paths, err := filepath.Glob(filepath.Join(dir, routine, "*.json"))
	if err != nil {
		return err
	}
	key := filepath.Join(dir, routine)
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

func ReadOutcomes(dir, routine string, since time.Time, dismissed map[string]time.Time) (Outcomes, error) {
	o := Outcomes{Closed: map[string]bool{}, Latest: map[string]Brief{}}
	for occ := range dismissed {
		o.Closed[occ] = true
	}
	err := Scan(dir, routine, since, func(r Brief) {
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

func (o Outcomes) Gap(occ occurrence.Occurrence) (runstatus.Gap, bool) {
	key := occurrence.Key(occ.At)
	if o.Closed[key] {
		return runstatus.Gap{}, false
	}
	g := runstatus.Gap{Occurrence: key, At: occ.At, Trigger: occ.Trigger}
	if r, ok := o.Latest[key]; ok {
		g.Outcome, g.Reason, g.Run = r.Outcome, r.Reason, r.ID
	} else if occ.Trigger == occurrence.Schedule {
		g.Outcome, g.Reason = runstatus.OutcomeMissed, "not run"
	} else {
		g.Reason = "not run yet"
	}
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
			gaps = append(gaps, runstatus.Gap{Occurrence: occ, At: r.At, Trigger: occurrence.Event, Outcome: r.Outcome, Reason: r.Reason, Run: r.ID})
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
	occurrence = sameOccurrence(occurrence)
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
