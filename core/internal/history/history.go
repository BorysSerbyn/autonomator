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
		if size += len(b); size > EventsCap {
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
	if e.Result != nil {
		e.Result.CapCalls()
	}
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
		if !f.Since.IsZero() && r.startedBefore(f.Since.Add(-Day)) {
			break
		}
		e, err := read(r.path(dir))
		if errors.Is(err, errReserved) {
			continue
		}
		if err != nil {
			return RunsPage{}, err
		}
		if !f.Since.IsZero() && e.StartedAt.Before(f.Since) {
			continue
		}
		if f.Limit > 0 && len(p.Runs) == f.Limit {
			p.More, p.Next = true, p.Runs[len(p.Runs)-1].ID
			break
		}
		p.Runs = append(p.Runs, e.Summary())
	}
	return p, nil
}

type runFile struct{ hook, started string }

func (r runFile) id() string { return r.hook + "/" + r.started }

func (r runFile) path(dir string) string { return filepath.Join(dir, r.hook, r.started+".json") }

func (r runFile) startedBefore(t time.Time) bool { return startedBefore(r.started, t) }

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
		files, err := names(filepath.Join(dir, h))
		if err != nil {
			return nil, err
		}
		for _, name := range files {
			if started, ok := strings.CutSuffix(name, ".json"); ok {
				out = append(out, runFile{hook: h, started: started})
			}
		}
	}
	slices.SortFunc(out, func(a, b runFile) int {
		return cmp.Or(strings.Compare(b.started, a.started), strings.Compare(b.hook, a.hook))
	})
	return out, nil
}

func names(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Readdirnames(-1)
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

type Retention struct {
	Before time.Time
	Most   int
	Keeps  func(hook string) time.Time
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
		keeps := r.Keeps(hook)
		for i, f := range files {
			if !keeps.IsZero() && !f.startedBefore(keeps) || i < r.Most && !f.startedBefore(r.Before) {
				continue
			}
			if err := os.Remove(f.path(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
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
	Backend    string
	CostUSD    float64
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
		Backend                string
		Result                 *struct {
			CostUSD float64
			Backend string
		}
	}
	if err := json.Unmarshal(b, &e); err != nil {
		return Brief{}, fmt.Errorf("%s: %w", path, err)
	}
	r := Brief{ID: e.ID, At: e.StartedAt, StartedAt: e.StartedAt, Occurrence: e.Occurrence, Outcome: e.Outcome, Reason: words.Clip(e.Reason, words.LineCap), ReasonSays: e.ReasonSays, Backend: e.Backend}
	if e.Result != nil {
		r.CostUSD, r.Backend = e.Result.CostUSD, cmp.Or(e.Result.Backend, e.Backend)
	}
	if e.For != nil {
		r.At = *e.For
	}
	return r, nil
}

func Scan(dir, hook string, since time.Time, visit func(Brief)) error {
	files, err := runFiles(dir, hook)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.startedBefore(since.Add(-Day)) {
			break
		}
		b, err := os.ReadFile(f.path(dir))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		r, err := readBrief(f.path(dir), b)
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
