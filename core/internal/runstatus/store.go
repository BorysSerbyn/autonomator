package runstatus

import (
	"bytes"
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
)

// Load reads the status file; a missing file is an empty status.
func Load(path string) (*Status, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Status{SchemaVersion: SchemaVersion, Health: HealthNone, Routines: []Routine{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var s Status
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Record stores a routine's latest run. A routine Sync hasn't listed yet is
// added as enabled; the next Sync corrects that.
func Record(path, routine string, run Run, now time.Time) error {
	return record(path, routine, false, run, now)
}

// RecordHook stores a hook's latest run, as Record does a routine's.
func RecordHook(path, hook string, run Run, now time.Time) error {
	return record(path, hook, true, run, now)
}

func record(path, name string, hook bool, run Run, now time.Time) error {
	return update(path, now, func(s *Status) {
		for _, list := range [][]Routine{s.Routines, s.Hooks} {
			for i := range list {
				if list[i].Name == name {
					list[i].LastRun = &run
					return
				}
			}
		}
		entry := Routine{Name: name, Enabled: true, LastRun: &run}
		if hook {
			s.Hooks = append(s.Hooks, entry)
		} else {
			s.Routines = append(s.Routines, entry)
		}
	})
}

// Setup is how a routine (or a hook) is set up on the device, as Sync
// records it.
type Setup struct {
	Enabled   bool
	NextRunAt *time.Time
	// Problem is what keeps it from running; a hook's, besides its
	// watcher's (WatcherProblem).
	Problem string
	// Hook lists it among the hooks; Watcher is the watcher it listens to,
	// and WatcherProblem what's wrong with that watcher, said about it.
	Hook                    bool
	Watcher, WatcherProblem string
	// TurnOn is true when every problem is one turning it on fixes (it,
	// or its watcher, isn't trusted): setup lists it, so it's no reason of
	// its own.
	TurnOn bool
	// Gaps is how many gaps it has (none when its runs supersede), and
	// OldestGap the oldest (GapsOf); KeepGaps keeps those recorded instead.
	Gaps      int
	OldestGap *Gap
	KeepGaps  bool
	// CatchingUp is true while a catch-up of it runs: its progress is kept.
	// One that started after now is kept too: it began after this was
	// looked at.
	CatchingUp bool
}

// Sync makes the file list exactly the routines and hooks set up on the
// device, keeping their last runs (and when their health was reset).
// Removed ones (and their old failures) drop out.
func Sync(path string, setups map[string]Setup, now time.Time) error {
	return update(path, now, func(s *Status) {
		prev := map[string]Routine{}
		for _, r := range append(slices.Clone(s.Routines), s.Hooks...) {
			prev[r.Name] = r
		}
		s.Routines, s.Hooks = s.Routines[:0], nil
		for name, setup := range setups {
			entry := Routine{
				Name: name, Enabled: setup.Enabled, Problem: setup.Problem, TurnOn: setup.TurnOn,
				NextRunAt: setup.NextRunAt, LastRun: prev[name].LastRun, HealthResetAt: prev[name].HealthResetAt,
			}
			if c := prev[name].CatchingUp; c != nil && (setup.CatchingUp || c.StartedAt.After(now)) {
				entry.CatchingUp = c
			}
			entry.Gaps, entry.OldestGap = setup.Gaps, setup.OldestGap
			if setup.KeepGaps {
				entry.Gaps, entry.OldestGap = prev[name].Gaps, prev[name].OldestGap
			}
			if setup.Hook {
				entry.Watcher, entry.WatcherProblem = setup.Watcher, setup.WatcherProblem
				if setup.WatcherProblem != "" {
					entry.Problem = joinProblems(setup.Problem, watcherPart(setup.WatcherProblem))
				}
				s.Hooks = append(s.Hooks, entry)
			} else {
				s.Routines = append(s.Routines, entry)
			}
		}
	})
}

// SetGaps records a routine's (or a hook's) gaps, oldest first; one not
// listed yet is left to the next Sync.
func SetGaps(path, name string, gaps []Gap, now time.Time) error {
	return updateEntry(path, name, now, func(r *Routine) { r.Gaps, r.OldestGap = GapsOf(gaps) })
}

// SetCatchingUp records a routine's (or a hook's) catch-up under way; nil:
// none is.
func SetCatchingUp(path, name string, c *CatchingUp, now time.Time) error {
	return updateEntry(path, name, now, func(r *Routine) { r.CatchingUp = c })
}

// updateEntry changes the routine's or the hook's entry called name.
func updateEntry(path, name string, now time.Time, change func(*Routine)) error {
	return update(path, now, func(s *Status) {
		for _, list := range [][]Routine{s.Routines, s.Hooks} {
			for i := range list {
				if list[i].Name == name {
					change(&list[i])
				}
			}
		}
	})
}

// GapsOf is how many gaps there are, and the oldest (gaps oldest first).
func GapsOf(gaps []Gap) (int, *Gap) {
	if len(gaps) == 0 {
		return 0, nil
	}
	oldest := gaps[0]
	return len(gaps), &oldest
}

// watcherPart is a hook's problem about its watcher, as its Problem ends.
func watcherPart(watcherProblem string) string { return "its watcher " + watcherProblem }

// joinProblems is problems in one line, leaving out empty ones.
func joinProblems(problems ...string) string {
	var out []string
	for _, p := range problems {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "; ")
}

// ownProblem is what keeps a hook from running besides its watcher (all
// of a routine's Problem).
func ownProblem(r Routine) string {
	if r.WatcherProblem == "" {
		return r.Problem
	}
	return strings.TrimSuffix(strings.TrimSuffix(r.Problem, watcherPart(r.WatcherProblem)), "; ")
}

// ResetHealth resets the health of the routines and hooks named (others
// are left alone): what ran before now no longer counts toward it, until
// they run again. Their runs stay recorded as they were. The scheduler
// calls it when a permission one needs changes.
func ResetHealth(path string, names []string, now time.Time) error {
	return update(path, now, func(s *Status) {
		for _, list := range [][]Routine{s.Routines, s.Hooks} {
			for i := range list {
				if slices.Contains(names, list[i].Name) {
					at := now
					list[i].HealthResetAt = &at
				}
			}
		}
	})
}

// reset reports whether a routine's health was reset since its last run
// started (or it has none since): that run no longer counts toward its
// health. A run still going, or waiting for its turn, is current.
func reset(r Routine) bool {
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

// Heartbeat says the scheduler is alive: the status holds until now+ttl.
// Only the scheduler beats; other writers (manual runs) leave it alone.
func Heartbeat(path string, now time.Time, ttl time.Duration) error {
	return update(path, now, func(s *Status) {
		until := now.Add(ttl)
		s.ValidUntil = &until
	})
}

// health is the core's verdict at a given time: an error when the scheduler
// can't work, or when an enabled routine can't be scheduled, its last run
// didn't succeed (or is stuck running), or the scheduler didn't pick up its
// occurrence in time; attention when nothing is wrong but a notification waits to
// be acknowledged.
func health(s *Status, now time.Time) Health {
	h, _ := assess(s, now)
	return h
}

// overall is the app's health from what's true now, by precedence: error
// while anything is wrong, whatever else is true and whenever it came;
// attention while nothing is but something waits for me to acknowledge it;
// else what the routines and hooks make it (ok when any is on, none when
// none is). The one rule for the app's health (assess applies it).
func overall(wrong, attention bool, enabled Health) Health {
	switch {
	case wrong:
		return HealthError
	case attention:
		return HealthAttention
	default:
		return enabled
	}
}

// assess is health and the reasons for it, from one set of rules, all of
// them on the whole status as it is now (never on what changed last).
func assess(s *Status, now time.Time) (Health, []Reason) {
	reasons := []Reason{}
	// wrong counts the reasons that make it error; the rest (Acknowledge,
	// Gaps) need attention.
	wrong := 0
	if s.Problem != "" {
		reasons = append(reasons, Reason{Text: "The scheduler can't work", Detail: s.Problem})
		wrong++
	}
	if n := len(s.SetupLeft); n > 0 {
		reasons = append(reasons, Reason{Setup: true, Text: fmt.Sprintf("Finish Setup (%d to do)…", n),
			Detail: "Still to do: " + strings.Join(s.SetupLeft, ", ")})
		wrong++
	}
	attention := len(s.Waiting) > 0
	if attention {
		// No count: the menu's Notifications item gives it, and a short
		// line keeps the menu narrow.
		text, titles := "Needs acknowledgement", []string{}
		for _, w := range s.Waiting {
			titles = append(titles, w.Title)
		}
		reasons = append(reasons, Reason{Acknowledge: true, Text: text, Detail: strings.Join(titles, "\n")})
	}
	verdict := HealthNone
	for _, r := range s.Routines {
		if !r.Enabled {
			continue
		}
		if why := whyUnhealthy(r, now); why.Text != "" && !turnOnOnly(r) {
			reasons = append(reasons, why)
			wrong++
		} else if why := gapsReason(r); why.Text != "" && !turnOnOnly(r) {
			reasons = append(reasons, why)
			attention = true
		}
		verdict = HealthOK
	}
	// A watcher's problem is one reason, naming the hooks that listen to it;
	// theirs say only what else is wrong.
	listeners, watcherProblems := map[string][]string{}, map[string]string{}
	var failing []string
	for _, h := range s.Hooks {
		if !h.Enabled {
			continue
		}
		if h.WatcherProblem != "" && !h.TurnOn {
			if _, seen := watcherProblems[h.Watcher]; !seen {
				failing = append(failing, h.Watcher)
				watcherProblems[h.Watcher] = h.WatcherProblem
			}
			listeners[h.Watcher] = append(listeners[h.Watcher], h.Name)
			h.Problem = ownProblem(h)
		}
		if why := whyUnhealthy(h, now); why.Text != "" && !turnOnOnly(h) {
			why.Hook = true
			if strings.HasSuffix(why.Text, " can't be scheduled") {
				why.Text = h.Name + " can't run"
			}
			reasons = append(reasons, why)
			wrong++
		} else if why := gapsReason(h); why.Text != "" && !turnOnOnly(h) {
			why.Hook = true
			reasons = append(reasons, why)
			attention = true
		}
		verdict = HealthOK
	}
	sort.Strings(failing)
	for _, w := range failing {
		hooks, verb := listeners[w], "listens"
		if len(hooks) > 1 {
			verb = "listen"
		}
		reasons = append(reasons, Reason{Watcher: w,
			Text: fmt.Sprintf("%s (%s %s to it)", watcherProblems[w], andList(hooks), verb)})
		wrong++
	}
	for _, r := range s.Remotes {
		if down(r) {
			reasons = append(reasons, remoteDown(r, now))
			wrong++
			continue
		}
		for _, why := range r.Reasons {
			reasons = append(reasons, onRemote(r.Name, why))
		}
		switch r.Health {
		case HealthError:
			if len(r.Reasons) == 0 {
				reasons = append(reasons, Reason{Remote: r.Name, Text: r.Name + " has a problem"})
			}
			wrong++
		case HealthAttention:
			attention = true
		case HealthOK:
			verdict = HealthOK
		}
	}
	return overall(wrong > 0, attention, verdict), reasons
}

func down(r Remote) bool { return r.State != RemoteConnected || !r.SchedulerAlive }

func remoteDown(r Remote, now time.Time) Reason {
	why := Reason{Remote: r.Name, Detail: r.Problem}
	switch r.State {
	case RemoteUnreachable:
		why.Text = fmt.Sprintf("%s can't be reached (since %s)", r.Name, when(r.Since, now))
	case RemoteIncompatible:
		why.Text = fmt.Sprintf("%s runs an incompatible version (since %s)", r.Name, when(r.Since, now))
	case RemoteConnected:
		why.Text = r.Name + "'s scheduler isn't running"
	default:
		why.Text = r.Name + " isn't connected"
	}
	return why
}

func onRemote(remote string, why Reason) Reason {
	why.Remote, why.Text, why.Setup = remote, remote+": "+why.Text, false
	for _, name := range []*string{&why.Routine, &why.Run, &why.Watcher} {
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
	if down(r) {
		r.Health, r.Reasons, r.Busy = HealthError, nil, false
	}
	return r
}

// SetRemotes records the remotes' states; unchanged, it writes nothing.
func SetRemotes(path string, remotes []Remote, now time.Time) error {
	list := make([]Remote, 0, len(remotes))
	for _, r := range remotes {
		list = append(list, normalized(r))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return atomicfile.Locked(path, func() error {
		s, err := Load(path)
		if err != nil {
			return err
		}
		was, _ := json.Marshal(s.Remotes)
		if is, _ := json.Marshal(list); bytes.Equal(was, is) || len(s.Remotes)+len(list) == 0 {
			return nil
		}
		s.Remotes = list
		recompute(s, now)
		return atomicfile.WriteJSON(path, s)
	})
}

// SchedulerAlive is whether the scheduler's heartbeat still holds at now.
func (s *Status) SchedulerAlive(now time.Time) bool {
	return s.ValidUntil != nil && !now.After(*s.ValidUntil)
}

// Own is the status of this core alone, without its remotes.
func (s *Status) Own(now time.Time) *Status {
	own := *s
	own.Routines, own.Hooks, own.Remotes = slices.Clone(s.Routines), slices.Clone(s.Hooks), nil
	recompute(&own, now)
	return &own
}

// Red is what's red on this core, by what it's about: each routine, hook and
// watcher that makes health error, with the reason it gives.
func (s *Status) Red(now time.Time) map[string]Reason {
	red := map[string]Reason{}
	for _, why := range s.Own(now).Reasons {
		switch {
		case why.Gaps:
		case why.Watcher != "":
			red["watcher:"+why.Watcher] = why
		case why.Hook:
			red["hook:"+why.Routine] = why
		case why.Routine != "":
			red["routine:"+why.Routine] = why
		}
	}
	return red
}

// turnOnOnly is whether all that's wrong with an entry is that it, or its
// watcher, isn't trusted: setup's steps list it (its reason is setup's).
func turnOnOnly(r Routine) bool { return r.TurnOn && r.Problem != "" }

// andList is names as said: "a", "a and b", "a, b and c".
func andList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// summary is the state in a few words when there are no reasons.
func summary(h Health) string {
	switch h {
	case HealthOK:
		return "All good"
	case HealthNone:
		return "No routines enabled"
	default:
		return ""
	}
}

// routineState is a routine's own health and summary.
func routineState(r Routine, now time.Time) (Health, string) {
	return entryState(r, now, "Runs by hand")
}

// entryState is a routine's or a hook's own health and summary; idle is
// its summary with nothing scheduled.
func entryState(r Routine, now time.Time, idle string) (Health, string) {
	if !r.Enabled {
		return HealthNone, "Paused"
	}
	if turnOnOnly(r) {
		return HealthError, "Needs turning on"
	}
	if why := whyUnhealthy(r, now); why.Text != "" {
		return HealthError, why.Text
	}
	if run := r.LastRun; run != nil {
		switch run.Outcome {
		case OutcomeRunning:
			return HealthOK, "Running since " + run.StartedAt.Local().Format("15:04")
		case OutcomeQueued:
			return HealthOK, "Waiting for its turn"
		}
	}
	if text := gapsText(r); text != "" {
		return HealthAttention, text
	}
	summary := idle
	if r.NextRunAt != nil {
		summary = "Next: " + when(*r.NextRunAt, now)
	}
	if reset(r) {
		// Neither red nor green from before: it hasn't run since.
		return HealthNone, "Permissions changed; " + strings.ToLower(summary[:1]) + summary[1:]
	}
	return HealthOK, summary
}

// hookState is a hook's own health and summary: as a routine's, but it
// runs when its events come.
func hookState(h Routine, now time.Time) (Health, string) {
	health, summary := entryState(h, now, "Waiting for events")
	if health == HealthError && h.Problem != "" && !turnOnOnly(h) {
		return health, h.Name + " can't run"
	}
	return health, summary
}

// gapsText is what its gaps need, in words ("" with none): "3 runs to
// catch up, the oldest Mon 1 Dec 09:00".
func gapsText(r Routine) string {
	if r.Gaps == 0 || r.OldestGap == nil {
		return ""
	}
	oldest := r.OldestGap.At.Local().Format("Mon 2 Jan 15:04")
	if r.Gaps == 1 {
		return "1 run to catch up, " + oldest
	}
	return fmt.Sprintf("%s runs to catch up, the oldest %s", GapCount(r.Gaps), oldest)
}

// gapsReason is the attention its gaps need (Text empty with none).
func gapsReason(r Routine) Reason {
	text := gapsText(r)
	if text == "" {
		return Reason{}
	}
	return Reason{Routine: r.Name, Gaps: true, Text: r.Name + ": " + text, Run: r.OldestGap.Run}
}

// When is a time soon, as people say it (when).
func When(t, now time.Time) string { return when(t, now) }

// Stuck reports whether a run that's running is past its deadline plus
// StuckGrace (stuck).
func Stuck(run Run, now time.Time) bool { return run.Outcome == OutcomeRunning && stuck(run, now) }

// when is a time soon, as people say it: "today 09:20", "tomorrow 09:20",
// "Mon 09:20", or "Nov 30 09:20" further off.
func when(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	day := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.Local) }
	days := int(day(t).Sub(day(now)).Hours()/24 + 0.5)
	switch {
	case days == 0:
		return "today " + t.Format("15:04")
	case days == 1:
		return "tomorrow " + t.Format("15:04")
	case days > 1 && days < 7:
		return t.Format("Mon 15:04")
	default:
		return t.Format("Jan 2 15:04")
	}
}

// running reports whether a routine (or a hook) has a run going that isn't stuck.
func running(r Routine, now time.Time) bool {
	run := r.LastRun
	return run != nil && run.Outcome == OutcomeRunning && !stuck(*run, now)
}

// busy reports whether a routine or hook, here or on a remote, is running.
func busy(s *Status) bool {
	return slices.ContainsFunc(s.Routines, func(r Routine) bool { return r.Running }) ||
		slices.ContainsFunc(s.Hooks, func(r Routine) bool { return r.Running }) ||
		slices.ContainsFunc(s.Remotes, func(r Remote) bool { return r.Busy })
}

// stuck reports whether a running run is past its deadline plus StuckGrace
// (or MaxRunDuration, for runs recorded without one).
func stuck(run Run, now time.Time) bool {
	if run.Deadline != nil {
		return now.Sub(*run.Deadline) > StuckGrace
	}
	return now.Sub(run.StartedAt) > MaxRunDuration
}

// whyUnhealthy says why an enabled routine makes health error (Text empty
// when it doesn't).
func whyUnhealthy(r Routine, now time.Time) Reason {
	why := Reason{Routine: r.Name}
	if r.Problem != "" {
		why.Text, why.Detail = r.Name+" can't be scheduled", r.Problem
		return why
	}
	if r.NextRunAt != nil && now.Sub(*r.NextRunAt) > SchedulerGrace {
		why.Text = fmt.Sprintf("%s didn't start at %s", r.Name, r.NextRunAt.Local().Format("15:04"))
		why.Detail = "Its occurrence passed without a run: the scheduler may be stuck."
		return why
	}
	run := r.LastRun
	if run == nil || reset(r) {
		return why
	}
	if run.Outcome != OutcomeRunning {
		why.Run = run.ID // a run still going has no history record yet
	}
	switch run.Outcome {
	case OutcomeSuccess, OutcomeStopped, OutcomeQueued:
	case OutcomeRunning:
		if stuck(*run, now) {
			why.Text, why.Detail = r.Name+" is stuck", "Its run is still going past its deadline."
		}
	case OutcomeNeedsReauth:
		why.Text, why.Detail, why.Failed = r.Name+" needs a sign-in", run.Reason, true
	case OutcomeMissed:
		why.Text, why.Detail, why.Failed = r.Name+" missed its run", run.Reason, true
	case OutcomeSkipped:
		why.Text, why.Detail, why.Failed = r.Name+" was skipped", run.Reason, true
	default:
		why.Text, why.Detail, why.Failed = r.Name+" failed", run.Reason, true
	}
	return why
}

// SetSetup records the setup steps still to do (none: setup is done).
// Unchanged, it writes nothing (frontends following run status see no change).
func SetSetup(path string, left []string, now time.Time) error {
	if cur, err := Load(path); err == nil && slices.Equal(cur.SetupLeft, left) {
		return nil
	}
	return update(path, now, func(s *Status) { s.SetupLeft = left })
}

// WaitingShown is how many of the notifications waiting the status lists.
const WaitingShown = 50

// SetWaiting records how many notifications wait to be acknowledged, and the
// first WaitingShown of them, as waiting gives them (oldest first): called
// under the run-status lock, so the last of several writers records what the
// notifications file says last. Unchanged, it writes nothing.
func SetWaiting(path string, waiting func() ([]Waiting, error), now time.Time) error {
	return atomicfile.Locked(path, func() error {
		all, err := waiting()
		if err != nil {
			return err
		}
		s, err := Load(path)
		if err != nil {
			return err
		}
		list := all[:min(len(all), WaitingShown)]
		if slices.Equal(s.Waiting, list) && s.PendingAcknowledgements == len(all) {
			return nil
		}
		s.Waiting, s.PendingAcknowledgements = list, len(all)
		recompute(s, now)
		return atomicfile.WriteJSON(path, s)
	})
}

// SetProblem records why the scheduler can't work; "" clears it.
func SetProblem(path, problem string, now time.Time) error {
	return update(path, now, func(s *Status) { s.Problem = problem })
}

// MarkInterrupted fails every run still marked running or queued: called
// when the scheduler starts, so a run cut off by a crash or restart isn't
// lost. It returns the runs it failed, by routine.
func MarkInterrupted(path string, now time.Time) (map[string]Run, error) {
	marked := map[string]Run{}
	err := update(path, now, func(s *Status) {
		for _, list := range [][]Routine{s.Routines, s.Hooks} {
			for i := range list {
				if run := list[i].LastRun; run != nil && (run.Outcome == OutcomeRunning || run.Outcome == OutcomeQueued) {
					fin := now
					run.Reason = "interrupted: the scheduler stopped during the run"
					if run.Outcome == OutcomeQueued {
						run.Reason = "interrupted: the scheduler stopped while the run waited for its turn"
					}
					run.FinishedAt, run.Outcome = &fin, OutcomeFailed
					marked[list[i].Name] = *run
				}
			}
		}
	})
	return marked, err
}

// update applies fn under a cross-process lock (the daemon and manual runs
// both write), recomputes health and writes the file atomically, so readers
// never see a partial write.
func update(path string, now time.Time, fn func(*Status)) error {
	return atomicfile.UpdateJSON(path, Load, func(s *Status) error {
		fn(s)
		recompute(s, now)
		return nil
	})
}

// recompute sorts the lists and works out each entry's and the app's
// health, as of now.
func recompute(s *Status, now time.Time) {
	sort.Slice(s.Routines, func(i, j int) bool { return s.Routines[i].Name < s.Routines[j].Name })
	if s.Routines == nil {
		s.Routines = []Routine{}
	}
	s.SchemaVersion, s.UpdatedAt = SchemaVersion, now
	for i := range s.Routines {
		s.Routines[i].Health, s.Routines[i].Summary = routineState(s.Routines[i], now)
		s.Routines[i].Running = running(s.Routines[i], now)
	}
	sort.Slice(s.Hooks, func(i, j int) bool { return s.Hooks[i].Name < s.Hooks[j].Name })
	for i := range s.Hooks {
		s.Hooks[i].Health, s.Hooks[i].Summary = hookState(s.Hooks[i], now)
		s.Hooks[i].Running = running(s.Hooks[i], now)
	}
	s.Health, s.Reasons = assess(s, now)
	s.Summary = summary(s.Health)
	s.Busy = busy(s)
}
