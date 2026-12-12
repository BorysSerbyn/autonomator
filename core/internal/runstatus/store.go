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

func Record(path, routine string, run Run, now time.Time) error {
	return record(path, routine, false, run, now)
}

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

type Setup struct {
	Enabled               bool
	NextRunAt             *time.Time
	Problem               string
	Hook                  bool
	Stream, StreamProblem string
	TurnOn                bool
	Gaps                  int
	OldestGap             *Gap
	KeepGaps              bool
	CatchingUp            bool
}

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
				entry.Stream, entry.StreamProblem = setup.Stream, setup.StreamProblem
				if setup.StreamProblem != "" {
					entry.Problem = joinProblems(setup.Problem, streamPart(setup.StreamProblem))
				}
				s.Hooks = append(s.Hooks, entry)
			} else {
				s.Routines = append(s.Routines, entry)
			}
		}
	})
}

func SetGaps(path, name string, gaps []Gap, now time.Time) error {
	return updateEntry(path, name, now, func(r *Routine) { r.Gaps, r.OldestGap = GapsOf(gaps) })
}

func SetCatchingUp(path, name string, c *CatchingUp, now time.Time) error {
	return updateEntry(path, name, now, func(r *Routine) { r.CatchingUp = c })
}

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

func GapsOf(gaps []Gap) (int, *Gap) {
	if len(gaps) == 0 {
		return 0, nil
	}
	oldest := gaps[0]
	return len(gaps), &oldest
}

func streamPart(streamProblem string) string { return "its stream " + streamProblem }

func joinProblems(problems ...string) string {
	var out []string
	for _, p := range problems {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "; ")
}

func ownProblem(r Routine) string {
	if r.StreamProblem == "" {
		return r.Problem
	}
	return strings.TrimSuffix(strings.TrimSuffix(r.Problem, streamPart(r.StreamProblem)), "; ")
}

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

func Heartbeat(path string, now time.Time, ttl time.Duration) error {
	return update(path, now, func(s *Status) {
		until := now.Add(ttl)
		s.ValidUntil = &until
	})
}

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

func assess(s *Status, now time.Time) (Health, []Reason) {
	reasons := []Reason{}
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
	listeners, streamProblems := map[string][]string{}, map[string]string{}
	var failing []string
	for _, h := range s.Hooks {
		if !h.Enabled {
			continue
		}
		if h.StreamProblem != "" && !h.TurnOn {
			if _, seen := streamProblems[h.Stream]; !seen {
				failing = append(failing, h.Stream)
				streamProblems[h.Stream] = h.StreamProblem
			}
			listeners[h.Stream] = append(listeners[h.Stream], h.Name)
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
		reasons = append(reasons, Reason{Stream: w,
			Text: fmt.Sprintf("%s (%s %s to it)", streamProblems[w], andList(hooks), verb)})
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
	for _, name := range []*string{&why.Routine, &why.Run, &why.Stream} {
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

func (s *Status) SchedulerAlive(now time.Time) bool {
	return s.ValidUntil != nil && !now.After(*s.ValidUntil)
}

func (s *Status) Own(now time.Time) *Status {
	own := *s
	own.Routines, own.Hooks, own.Remotes = slices.Clone(s.Routines), slices.Clone(s.Hooks), nil
	recompute(&own, now)
	return &own
}

func (s *Status) Red(now time.Time) map[string]Reason {
	red := map[string]Reason{}
	for _, why := range s.Own(now).Reasons {
		switch {
		case why.Gaps:
		case why.Stream != "":
			red["stream:"+why.Stream] = why
		case why.Hook:
			red["hook:"+why.Routine] = why
		case why.Routine != "":
			red["routine:"+why.Routine] = why
		}
	}
	return red
}

func turnOnOnly(r Routine) bool { return r.TurnOn && r.Problem != "" }

func andList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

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

func routineState(r Routine, now time.Time) (Health, string) {
	return entryState(r, now, "Runs by hand")
}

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
			if run.Reason != "" {
				return HealthOK, strings.ToUpper(run.Reason[:1]) + run.Reason[1:]
			}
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
		return HealthNone, "Permissions changed; " + strings.ToLower(summary[:1]) + summary[1:]
	}
	return HealthOK, summary
}

func hookState(h Routine, now time.Time) (Health, string) {
	health, summary := entryState(h, now, "Waiting for events")
	if health == HealthError && h.Problem != "" && !turnOnOnly(h) {
		return health, h.Name + " can't run"
	}
	return health, summary
}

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

func gapsReason(r Routine) Reason {
	text := gapsText(r)
	if text == "" {
		return Reason{}
	}
	return Reason{Routine: r.Name, Gaps: true, Text: r.Name + ": " + text, Run: r.OldestGap.Run}
}

func When(t, now time.Time) string { return when(t, now) }

func Stuck(run Run, now time.Time) bool { return run.Outcome == OutcomeRunning && stuck(run, now) }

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

func running(r Routine, now time.Time) bool {
	run := r.LastRun
	return run != nil && run.Outcome == OutcomeRunning && !stuck(*run, now)
}

func busy(s *Status) bool {
	return slices.ContainsFunc(s.Routines, func(r Routine) bool { return r.Running }) ||
		slices.ContainsFunc(s.Hooks, func(r Routine) bool { return r.Running }) ||
		slices.ContainsFunc(s.Remotes, func(r Remote) bool { return r.Busy })
}

func stuck(run Run, now time.Time) bool {
	if run.Deadline != nil {
		return now.Sub(*run.Deadline) > StuckGrace
	}
	return now.Sub(run.StartedAt) > MaxRunDuration
}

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
		why.Run = run.ID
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

func SetSetup(path string, left []string, now time.Time) error {
	if cur, err := Load(path); err == nil && slices.Equal(cur.SetupLeft, left) {
		return nil
	}
	return update(path, now, func(s *Status) { s.SetupLeft = left })
}

const WaitingShown = 50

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

func SetProblem(path, problem string, now time.Time) error {
	return update(path, now, func(s *Status) { s.Problem = problem })
}

func MarkInterrupted(path string, now time.Time, cutOff func(name string, run Run) bool) (map[string]Run, error) {
	marked := map[string]Run{}
	err := update(path, now, func(s *Status) {
		for _, list := range [][]Routine{s.Routines, s.Hooks} {
			for i := range list {
				if run := list[i].LastRun; run != nil && (run.Outcome == OutcomeRunning || run.Outcome == OutcomeQueued) && cutOff(list[i].Name, *run) {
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

func update(path string, now time.Time, fn func(*Status)) error {
	return atomicfile.UpdateJSON(path, Load, func(s *Status) error {
		fn(s)
		recompute(s, now)
		return nil
	})
}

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
