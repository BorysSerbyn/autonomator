package runstatus

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Load(path string) (*Status, error) {
	return loadJSON(path, &Status{SchemaVersion: SchemaVersion, Health: HealthNone, Entries: []Entry{}})
}

func loadJSON[T any](path string, empty *T) (*T, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return nil, err
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func Write(path string, now time.Time, build func(was *Status) (*Status, error)) error {
	return atomicfile.Locked(path, func() error {
		was, err := Load(path)
		if err != nil {
			was = &Status{}
		}
		s, err := build(was)
		if err != nil {
			return err
		}
		s.ValidUntil = was.ValidUntil
		s.settle(was.UpdatedAt)
		before, _ := json.Marshal(was)
		if after, _ := json.Marshal(s); string(before) == string(after) {
			return nil
		}
		s.UpdatedAt = now
		return atomicfile.WriteJSON(path, s)
	})
}

func Heartbeat(path string, now time.Time, ttl time.Duration) error {
	return atomicfile.UpdateJSON(path, Load, func(s *Status) error {
		until := now.Add(ttl)
		s.ValidUntil = &until
		return nil
	})
}

func (s *Status) settle(now time.Time) {
	sort.Slice(s.Entries, func(i, j int) bool { return s.Entries[i].Name < s.Entries[j].Name })
	if s.Entries == nil {
		s.Entries = []Entry{}
	}
	s.SchemaVersion, s.UpdatedAt, s.Health = SchemaVersion, now, s.verdict()
	s.Busy = slices.ContainsFunc(s.Entries, func(r Entry) bool { return r.Running }) ||
		slices.ContainsFunc(s.Remotes, func(r Remote) bool { return r.Busy })
}

func (s *Status) verdict() Health {
	worst := HealthNone
	for _, why := range s.Reasons {
		if why.Health == HealthError {
			return HealthError
		}
		worst = HealthAttention
	}
	if worst == HealthNone && (slices.ContainsFunc(s.Entries, func(e Entry) bool { return e.Enabled }) ||
		slices.ContainsFunc(s.Remotes, func(r Remote) bool { return r.Health == HealthOK })) {
		return HealthOK
	}
	return worst
}

func (s *Status) Own() *Status {
	own := *s
	own.Remotes, own.Reasons = nil, slices.DeleteFunc(slices.Clone(s.Reasons), func(why Reason) bool { return why.Remote != "" })
	own.Health = own.verdict()
	return &own
}

func (r *Entry) Settle(now time.Time) {
	if r.LastRun != nil {
		r.LastRun.Health = r.LastRun.Outcome.Health()
	}
	r.Running = running(*r, now)
	r.Target = Target{Hook: r.Name, Section: r.Section}.Aimed("")
}

func (r Entry) Calm(now time.Time) (Health, said.Text) {
	if run := r.LastRun; run != nil {
		switch run.Outcome {
		case OutcomeRunning:
			return HealthOK, said.T("Running since " + run.StartedAt.Local().Format("15:04"))
		case OutcomeQueued:
			if !run.ReasonSays.IsZero() {
				return HealthOK, capitalized(run.ReasonSays)
			}
			if run.Reason != "" {
				return HealthOK, capitalized(said.T(run.Reason))
			}
			return HealthOK, said.T("Waiting for its turn")
		}
	}
	summary := "Runs by hand"
	switch {
	case r.Stream != "":
		summary = "Waiting for events"
	case r.NextRunAt != nil:
		summary = "Next: " + words.Soon(*r.NextRunAt, now)
	}
	if reset(r.Ran) {
		return HealthNone, said.T("Permissions changed; " + strings.ToLower(summary[:1]) + summary[1:])
	}
	return HealthOK, said.T(summary)
}

func (s *Status) Red() map[string]Reason {
	red := map[string]Reason{}
	for _, why := range slices.Backward(s.Reasons) {
		switch {
		case why.Health != HealthError || why.Remote != "" || why.Setup:
		case why.Stream != "":
			red["stream:"+why.Stream] = why
		case why.Hook != "":
			red["routine:"+why.Hook] = why
		}
	}
	return red
}

type Facts struct {
	Problem said.Text      `json:"problem,omitzero"`
	Hooks   map[string]Ran `json:"hooks,omitempty"`
	Remotes []Remote       `json:"remotes,omitempty"`
}

func LoadFacts(path string) (*Facts, error) { return loadJSON(path, &Facts{}) }

func (f *Facts) Ran(name string) Ran {
	if f == nil {
		return Ran{}
	}
	return f.Hooks[name]
}

func updateFacts(path string, change func(*Facts)) error {
	return atomicfile.UpdateJSON(path, LoadFacts, func(f *Facts) error {
		if f.Hooks == nil {
			f.Hooks = map[string]Ran{}
		}
		change(f)
		return nil
	})
}

func updateRan(path, name string, change func(*Ran)) error {
	return updateFacts(path, func(f *Facts) {
		r := f.Hooks[name]
		change(&r)
		f.Hooks[name] = r
	})
}

func Record(path, name string, run Run) error {
	return updateRan(path, name, func(r *Ran) { r.LastRun = &run })
}

func SetGaps(path, name string, gaps []Gap) error {
	return updateRan(path, name, func(r *Ran) { r.Gaps, r.OldestGap = GapsOf(gaps) })
}

func SetCatchingUp(path, name string, c *CatchingUp) error {
	return updateRan(path, name, func(r *Ran) { r.CatchingUp = c })
}

func SetProblem(path string, problem said.Text) error {
	if f, err := LoadFacts(path); err == nil && f.Problem.String() == problem.String() {
		return nil
	}
	return updateFacts(path, func(f *Facts) { f.Problem = problem })
}

func GapsOf(gaps []Gap) (int, *Gap) {
	if len(gaps) == 0 {
		return 0, nil
	}
	oldest := gaps[0]
	return len(gaps), &oldest
}

func ResetHealth(path string, names []string, now time.Time) error {
	return updateFacts(path, func(f *Facts) {
		for _, name := range names {
			r := f.Hooks[name]
			at := now
			r.HealthResetAt = &at
			f.Hooks[name] = r
		}
	})
}

func reset(r Ran) bool {
	if r.HealthResetAt == nil {
		return false
	}
	run := r.LastRun
	if run == nil {
		return true
	}
	if run.Outcome == OutcomeRunning || run.Outcome == OutcomeQueued {
		return false
	}
	return run.StartedAt.Before(*r.HealthResetAt)
}

func MarkInterrupted(path string, now time.Time, mark func(name string, run Run) bool) (map[string]Run, error) {
	marked := map[string]Run{}
	err := updateFacts(path, func(f *Facts) {
		for name, r := range f.Hooks {
			if run := r.LastRun; run != nil && (run.Outcome == OutcomeRunning || run.Outcome == OutcomeQueued) && mark(name, *run) {
				fin := now
				run.Reason, run.ReasonSays = "interrupted: the scheduler stopped during the run", said.Text{}
				if run.Outcome == OutcomeQueued {
					run.Reason = "interrupted: the scheduler stopped while the run waited for its turn"
				}
				run.FinishedAt, run.Outcome = &fin, OutcomeFailed
				marked[name] = *run
			}
		}
	})
	return marked, err
}

func SetRemotes(path string, remotes []Remote) (bool, error) {
	list := make([]Remote, 0, len(remotes))
	for _, r := range remotes {
		list = append(list, normalized(r))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	changed := false
	err := updateFacts(path, func(f *Facts) {
		was, _ := json.Marshal(f.Remotes)
		is, _ := json.Marshal(list)
		changed = string(was) != string(is) && len(f.Remotes)+len(list) > 0
		f.Remotes = list
	})
	return changed, err
}

func RemoteDown(r Remote, now time.Time) said.Text {
	since := words.Soon(r.Since, now)
	switch {
	case r.State == RemoteUnreachable:
		return said.F("%s can't be reached (since %s)", r.Name, since)
	case r.State == RemoteIncompatible:
		return said.F("%s runs an incompatible version (since %s)", r.Name, since)
	case r.State != RemoteConnected:
		return said.T(r.Name + " isn't connected")
	case !r.SchedulerAlive:
		return said.T(r.Name + "'s scheduler isn't running")
	}
	return said.Text{}
}

func RemoteFix(r Remote) said.Text {
	check := said.T("`", said.Cmd("remotes", "check", r.Name), "`")
	switch {
	case r.State == RemoteUnreachable:
		return said.T("run `ssh "+r.Destination+"` yourself to see why, then ", check)
	case r.State == RemoteIncompatible:
		return said.T("update " + product.Name + " here or on " + r.Name + ", so both speak the same protocol")
	case r.State != RemoteConnected:
		return check
	case !r.SchedulerAlive:
		return said.T("`", said.Cmd("login-items", "start"), "` on "+r.Name)
	}
	return said.Text{}
}

func capitalized(t said.Text) said.Text {
	if len(t.Parts) > 0 && t.Parts[0].Text != "" {
		t.Parts = append([]said.Part{{Text: words.Capitalize(t.Parts[0].Text)}}, t.Parts[1:]...)
	}
	return t
}

func OnRemote(remote string, why Reason) Reason {
	why.Remote, why.Text = remote, remote+": "+why.Text
	if why.Action == "show-setup" {
		why.Action = "show-remotes"
	}
	for _, name := range []*string{&why.Hook, &why.Run, &why.Stream} {
		if *name != "" {
			*name = remote + ":" + *name
		}
	}
	return why
}

func normalized(r Remote) Remote {
	if r.State == RemoteConnected {
		r.LastSeen = nil
	}
	if r.Down() {
		r.Health, r.Reasons, r.Busy = HealthError, nil, false
	}
	return r
}

func (s *Status) SchedulerAlive(now time.Time) bool {
	return s.ValidUntil != nil && !now.After(*s.ValidUntil)
}

func GapsSaid(gaps int, oldest time.Time) said.Text { return said.T(GapsText(gaps, oldest)) }

func GapsText(n int, oldest time.Time) string {
	at := oldest.Local().Format("Mon 2 Jan 15:04")
	if n == 1 {
		return "1 run to catch up, " + at
	}
	return fmt.Sprintf("%s runs to catch up, the oldest %s", GapCount(n), at)
}

func (o Outcome) Text() string {
	switch o {
	case OutcomeNeedsReauth:
		return "needs a sign-in"
	case OutcomeMissed:
		return "missed its run"
	case OutcomeSkipped:
		return "was skipped"
	case OutcomeFailed:
		return "failed"
	case OutcomeRunning:
		return "is running"
	case OutcomeQueued:
		return "is waiting for its turn"
	case OutcomeStopped:
		return "was stopped"
	}
	return "succeeded"
}

func running(r Entry, now time.Time) bool {
	run := r.LastRun
	return run != nil && run.Outcome == OutcomeRunning && !stuck(*run, now)
}

func stuck(run Run, now time.Time) bool {
	if run.Deadline != nil {
		return now.Sub(*run.Deadline) > StuckGrace
	}
	return now.Sub(run.StartedAt) > MaxRunDuration
}

func Stuck(run Run, now time.Time) bool { return run.Outcome == OutcomeRunning && stuck(run, now) }

func (r Entry) RunTrouble(now time.Time) (what said.Text, run string) {
	if r.NextRunAt != nil && now.Sub(*r.NextRunAt) > SchedulerGrace {
		return said.F("%s didn't start at %s: the scheduler may be stuck", r.Name, r.NextRunAt.Local().Format("15:04")), ""
	}
	last := r.LastRun
	switch {
	case last == nil || reset(r.Ran):
	case last.Outcome == OutcomeRunning && stuck(*last, now):
		return said.T(r.Name + " is stuck: its run is still going past its deadline"), ""
	case last.Outcome != OutcomeRunning && last.Outcome.Health() == HealthError:
		return said.T(r.Name + " " + last.Outcome.Text()), last.ID
	}
	return said.Text{}, ""
}

const WaitingShown = 50
