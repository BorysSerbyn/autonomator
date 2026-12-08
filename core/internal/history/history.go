// Package history keeps one record per routine run on disk:
// <dir>/<routine>/<started>.json. Every run that was due leaves a record:
// executed runs (any outcome), a missed slot and runs cut off by a restart. Dry
// runs leave none. `autono runs` reads it; retention prunes it.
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
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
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

// RunID is the ID a run started at started gets in history, e.g.
// "standup/2026-11-19T092022.123456789", known before the run is saved.
func RunID(routine string, started time.Time) string {
	return routine + "/" + stamp(started)
}

// Entry is one run's record.
type Entry struct {
	// ID is "<routine>/<started>", e.g. "standup/2026-11-19T092022".
	ID      string `json:"id"`
	Routine string `json:"routine"`
	// Kind is the routine's kind: program for a program; absent for an LLM
	// routine (llm).
	Kind string `json:"kind,omitempty" jsonschema:"enum=llm,enum=program"`
	// Trigger is what started the run: "schedule", "manual", "backfill" (a
	// routine's catch-up, as of its occurrence's time) or (a hook's) "event".
	Trigger string `json:"trigger"`
	// TriggerID identifies the occurrence, e.g. "schedule:2026-11-19T09:20:00".
	TriggerID string `json:"triggerId,omitempty"`
	// For is the time the run is for: the schedule slot, the occurrence a
	// catch-up ran, or the start of a manual run. Its inputs (today, since) follow it.
	For *time.Time `json:"for,omitempty"`
	// Occurrence is the one time it was due that the record is about: a
	// routine's For (OccurrenceAt), a hook's event (<watcher>:<event ID>,
	// its batch's latest). Records written before occurrences get it from
	// For (or StartedAt) and their events when read.
	Occurrence string `json:"occurrence,omitempty"`
	// Dismissed is true, when it's shown, for a run whose occurrence I
	// dismissed; never kept.
	Dismissed bool `json:"dismissed,omitempty"`
	// SessionID is the run's saved agent CLI session, if it kept one.
	SessionID string `json:"sessionId,omitempty"`
	// Folder is the folder the run worked in (where its session resumes
	// from), unless it was an empty temporary one.
	Folder string `json:"folder,omitempty"`
	// Slot is how records written before occurrences said For (schedule only).
	Slot       *time.Time `json:"slot,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	// Outcome and Reason are the run's result, as recorded in run status.
	Outcome runstatus.Outcome `json:"outcome"`
	Reason  string            `json:"reason,omitempty"`
	// Inputs the routine ran with (e.g. today, since): what the run covered.
	Inputs map[string]any `json:"inputs,omitempty"`
	// Result is the agent's result, for an LLM routine's runs that got as
	// far as the model.
	Result *agent.Result `json:"result,omitempty"`
	// Program is how a program's run went, for runs that got as far as
	// starting it.
	Program *programs.Execution `json:"program,omitempty"`
	// Hook is true for a hook's run.
	Hook bool `json:"hook,omitempty"`
	// Events are what a hook's run was for: the event (a batch: the events)
	// its watcher printed, or the sample it was fired with.
	Events []watchers.Event `json:"events,omitempty"`
	// Error is how records written before outcomes were recorded said a run failed.
	Error string `json:"error,omitempty"`
}

// Summary is an entry without the agent result, for listings.
type Summary struct {
	ID      string `json:"id"`
	Routine string `json:"routine"`
	// Kind is the routine's kind: program for a program; absent for an LLM
	// routine (llm).
	Kind string `json:"kind,omitempty" jsonschema:"enum=llm,enum=program"`
	// Hook is true for a hook's run.
	Hook       bool              `json:"hook,omitempty"`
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
	// Backend is what ran it (an llm.backend value), when it got as far as the model.
	Backend string `json:"backend,omitempty"`
	// CostUSD is the run's cost at API list prices: runs on Anthropic's API only (a Claude
	// plan's runs have no cost).
	CostUSD float64 `json:"costUsd,omitempty"`
}

// OccurrenceAt is a routine's occurrence at t: its time, in RFC 3339 and
// UTC, so it's the same key whatever the time zone.
func OccurrenceAt(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// sameOccurrence is occ as OccurrenceAt writes it: one written with an
// offset (before keys were UTC) is its instant in UTC; a hook's is as is.
func sameOccurrence(occ string) string {
	if t, err := time.Parse(time.RFC3339, occ); err == nil {
		return OccurrenceAt(t)
	}
	return occ
}

// EventOccurrence is a hook's occurrence for its events: the latest's
// (empty with none).
func EventOccurrence(evs []watchers.Event) string {
	if len(evs) == 0 {
		return ""
	}
	last := evs[len(evs)-1]
	return last.Watcher + ":" + last.ID
}

// Reserve claims the record of a run of routine started at started, a
// nanosecond later each time one has it already (another run, in any
// process), and returns its ID.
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

// Save writes e as the record e.ID names, reserving one when it has none.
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

// Filter selects runs for List. Zero values match everything.
type Filter struct {
	Routine string
	Since   time.Time
	Limit   int // newest first; 0 = no limit
}

// List returns run summaries, newest first. A missing history is empty.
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

// RunsPage is a page of runs, newest first; Next is the run to continue before, when there are More.
type RunsPage struct {
	Runs []Summary `json:"runs"`
	More bool      `json:"more"`
	Next string    `json:"next,omitempty"`
}

// ListPage is List a page at a time: at most f.Limit runs, from just before the run before (the start when empty).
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

// ErrNotFound means no run has that ID.
var ErrNotFound = errors.New("no such run")

// Get returns one run by ID ("<routine>/<started>").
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

// Public is the run without its detail: only the fields it lists.
func (e *Entry) Public() *Entry {
	p := &Entry{
		ID: e.ID, Routine: e.Routine, Kind: e.Kind, Trigger: e.Trigger, TriggerID: e.TriggerID, For: e.For, Occurrence: e.Occurrence,
		StartedAt: e.StartedAt, FinishedAt: e.FinishedAt, Outcome: e.Outcome, Reason: e.Reason, Hook: e.Hook,
	}
	if r := e.Result; r != nil {
		p.Result = &agent.Result{Text: r.Text, Outcome: r.Outcome, Reason: r.Reason, DryRun: r.DryRun, Writes: []agent.Write{}}
	}
	if x := e.Program; x != nil {
		p.Program = &programs.Execution{ExitCode: x.ExitCode, Summary: x.Summary, DryRun: x.DryRun}
	}
	return p
}

// Prune deletes records older than cutoff.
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

// Day is the slack List gives a record's file name, whose time has no zone.
const Day = 24 * time.Hour

// startedBefore says whether the record at path started before t, by its
// file name (false when the name doesn't say).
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
	if e.For == nil && e.Slot != nil { // written before occurrences
		e.For, e.Slot = e.Slot, nil
	}
	if e.Result != nil && e.Result.Writes == nil { // written as null before runs started with an empty list
		e.Result.Writes = []agent.Write{}
	}
	return &e, nil
}

// Brief is what gaps need of a record.
type Brief struct {
	ID string
	// At is the time it was for (For), else when it started.
	At         time.Time
	StartedAt  time.Time
	Occurrence string
	Outcome    runstatus.Outcome
	Reason     string
}

// readBrief reads only what Brief has of the record b at path, as records
// written before occurrences and outcomes are read.
func readBrief(path string, b []byte) (Brief, error) {
	if len(b) == 0 {
		return Brief{}, errReserved
	}
	var e struct {
		ID, Routine, Occurrence, Reason, Error string
		For, Slot                              *time.Time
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
	if e.For == nil {
		e.For = e.Slot // written before occurrences
	}
	if e.For != nil {
		r.At = *e.For
	}
	switch {
	case r.Occurrence != "":
	case len(e.Events) > 0:
		r.Occurrence = EventOccurrence(e.Events)
	default:
		r.Occurrence = OccurrenceAt(r.At)
	}
	r.Occurrence = sameOccurrence(r.Occurrence)
	if r.Outcome == "" { // written before outcomes were recorded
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

// Scan calls visit with each record of routine (or a hook) started since a
// time, reading only what Brief has, one file at a time.
func Scan(dir, routine string, since time.Time, visit func(Brief)) error {
	if !plainName(routine) {
		return fmt.Errorf("no routine or hook is named %q", routine)
	}
	paths, err := filepath.Glob(filepath.Join(dir, routine, "*.json"))
	if err != nil {
		return err
	}
	for _, p := range paths {
		if startedBefore(p, since.Add(-Day)) {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		r, err := readBrief(p, b)
		if errors.Is(err, errReserved) {
			continue
		}
		if err != nil {
			return err
		}
		if !r.StartedAt.Before(since) {
			visit(r)
		}
	}
	return nil
}

// Outcomes are what a routine's (or a hook's) records say of their
// occurrences: those closed for good (a success, or dismissed), and the
// latest record of each other one.
type Outcomes struct {
	Closed map[string]bool
	Latest map[string]Brief
}

// ReadOutcomes are the Outcomes of routine's records started since a time,
// with the occurrences dismissed.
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

// Gap is the occurrence occ, due at at, as a gap, when it is one: as its
// latest record has it, or missed with none.
func (o Outcomes) Gap(occ string, at time.Time) (runstatus.Gap, bool) {
	if o.Closed[occ] {
		return runstatus.Gap{}, false
	}
	r, ok := o.Latest[occ]
	if !ok {
		return runstatus.Gap{Occurrence: occ, At: at, Outcome: runstatus.OutcomeMissed, Reason: "not run"}, true
	}
	return runstatus.Gap{Occurrence: occ, At: at, Outcome: r.Outcome, Reason: r.Reason, Run: r.ID}, true
}

// Gaps are a hook's gaps since a time, oldest first, the latest
// runstatus.MaxGaps: each occurrence recorded (an event) that's open.
func Gaps(dir, hook string, since time.Time, dismissed map[string]time.Time) ([]runstatus.Gap, error) {
	o, err := ReadOutcomes(dir, hook, since, dismissed)
	if err != nil {
		return nil, err
	}
	gaps := []runstatus.Gap{}
	for occ, r := range o.Latest {
		if !r.At.Before(since) {
			g, _ := o.Gap(occ, r.At)
			gaps = append(gaps, g)
		}
	}
	slices.SortFunc(gaps, func(x, y runstatus.Gap) int {
		return cmp.Or(x.At.Compare(y.At), strings.Compare(x.Occurrence, y.Occurrence))
	})
	return gaps[max(0, len(gaps)-runstatus.MaxGaps):], nil
}

// Dismissed are the occurrences dismissed in the file at path, by when: each
// closed as a success closes one. A missing file has none.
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

// Dismiss adds occurrences to the file at path, dismissed at now, keeping
// only those dismissed since keep (older ones are past any window).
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

// Recorded says whether a hook (or a routine) has a record of occurrence
// among those started since a time.
func Recorded(dir, name, occurrence string, since time.Time) (bool, error) {
	occurrence = sameOccurrence(occurrence)
	found := false
	err := Scan(dir, name, since, func(r Brief) { found = found || r.Occurrence == occurrence })
	return found, err
}

// Backfilled are the occurrences backfilled in the file at path, oldest
// first. A missing file has none.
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

// SetBackfilled makes the file at path list the occurrences at, oldest
// first, once each (none: it's removed).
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
