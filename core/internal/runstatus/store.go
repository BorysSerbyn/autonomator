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

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Load(path string) (*Status, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Status{SchemaVersion: SchemaVersion, Health: HealthNone, Entries: []Entry{}}, nil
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

func Record(path, name, section string, run Run, now time.Time) error {
	return update(path, now, func(s *Status) {
		for i := range s.Entries {
			if s.Entries[i].Name == name {
				s.Entries[i].LastRun = &run
				return
			}
		}
		s.Entries = append(s.Entries, Entry{Name: name, Section: section, Enabled: true, LastRun: &run})
	})
}

type Setup struct {
	Entry
	KeepGaps, CatchingUp bool
}

func Sync(path string, setups map[string]Setup, now time.Time) error {
	return update(path, now, func(s *Status) {
		prev := map[string]Entry{}
		for _, r := range s.Entries {
			prev[r.Name] = r
		}
		s.Entries = s.Entries[:0]
		for name, setup := range setups {
			setup.Name = name
			s.Entries = append(s.Entries, setup.After(prev[name], setup.KeepGaps, setup.CatchingUp, now))
		}
	})
}

func SetGaps(path, name string, gaps []Gap, now time.Time) error {
	return updateEntry(path, name, now, func(r *Entry) { r.Gaps, r.OldestGap = GapsOf(gaps) })
}

func SetCatchingUp(path, name string, c *CatchingUp, now time.Time) error {
	return updateEntry(path, name, now, func(r *Entry) { r.CatchingUp = c })
}

func updateEntry(path, name string, now time.Time, change func(*Entry)) error {
	return update(path, now, func(s *Status) {
		for i := range s.Entries {
			if s.Entries[i].Name == name {
				change(&s.Entries[i])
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

func ResetHealth(path string, names []string, now time.Time) error {
	return update(path, now, func(s *Status) {
		for i := range s.Entries {
			if slices.Contains(names, s.Entries[i].Name) {
				at := now
				s.Entries[i].HealthResetAt = &at
			}
		}
	})
}

func reset(r Entry) bool {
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
		reasons = append(reasons, Reason{Target: Target{Action: "show-app"}, Health: HealthError, Text: "The scheduler can't work", Detail: s.Problem})
		wrong++
	}
	if n := len(s.SetupLeft); n > 0 {
		reasons = append(reasons, Reason{Target: Target{Action: "show-setup"}, Health: HealthError, Text: fmt.Sprintf("Finish Setup (%d to do)…", n),
			Detail: "Still to do: " + strings.Join(s.SetupLeft, ", ")})
		wrong++
	}
	attention := len(s.Waiting) > 0
	if attention {
		text, titles := "Needs acknowledgement", []string{}
		for _, w := range s.Waiting {
			titles = append(titles, w.Title)
		}
		reasons = append(reasons, Reason{Target: Target{Action: "show-notifications"}, Health: HealthAttention, Text: text, Detail: strings.Join(titles, "\n")})
	}
	verdict := HealthNone
	listeners, streamProblems := map[string][]string{}, map[string][]Problem{}
	var failing []string
	for _, r := range s.Entries {
		if !r.Enabled {
			continue
		}
		own, stream := r.split()
		if len(stream) > 0 && !r.TurnOn {
			if _, seen := streamProblems[r.Stream]; !seen {
				failing = append(failing, r.Stream)
				streamProblems[r.Stream] = stream
			}
			listeners[r.Stream] = append(listeners[r.Stream], r.Name)
			r.Problems = own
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
	sort.Strings(failing)
	for _, w := range failing {
		listening, verb := listeners[w], "listens"
		if len(listening) > 1 {
			verb = "listen"
		}
		reasons = append(reasons, Reason{Target: Target{Stream: w}.Aimed(""), Health: HealthError,
			Text: fmt.Sprintf("%s (%s %s to it)", texts(streamProblems[w]), words.And(listening), verb)})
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
				reasons = append(reasons, Reason{Target: Target{Action: "show-remotes", Remote: r.Name}, Health: HealthError, Text: r.Name + " has a problem"})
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
	text, _ := r.Down(now)
	return Reason{Target: Target{Action: "show-remotes", Remote: r.Name}, Health: HealthError, Text: text, Detail: r.Problem}
}

func onRemote(remote string, why Reason) Reason {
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
	own.Entries, own.Remotes = slices.Clone(s.Entries), nil
	recompute(&own, now)
	return &own
}

func (s *Status) Red(now time.Time) map[string]Reason {
	red := map[string]Reason{}
	for _, why := range s.Own(now).Reasons {
		switch {
		case why.Health != HealthError:
		case why.Stream != "":
			red["stream:"+why.Stream] = why
		case why.Hook != "":
			red[vocabulary.ClockNoun+":"+why.Hook] = why
		}
	}
	return red
}

func turnOnOnly(r Entry) bool { return r.TurnOn && len(r.Problems) > 0 }

func (r Entry) split() (own, stream []Problem) {
	for _, p := range r.Problems {
		if p.Stream != "" {
			stream = append(stream, p)
		} else {
			own = append(own, p)
		}
	}
	return own, stream
}

func texts(ps []Problem) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Text
	}
	return strings.Join(out, "; ")
}

func summary(h Health) string {
	switch h {
	case HealthOK:
		return "All good"
	case HealthNone:
		return "No " + vocabulary.ClockNouns + " enabled"
	default:
		return ""
	}
}

func entryState(r Entry, now time.Time) (Health, string) {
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
	summary := "Runs by hand"
	switch {
	case r.Stream != "":
		summary = "Waiting for events"
	case r.NextRunAt != nil:
		summary = "Next: " + when(*r.NextRunAt, now)
	}
	if reset(r) {
		return HealthNone, "Permissions changed; " + strings.ToLower(summary[:1]) + summary[1:]
	}
	return HealthOK, summary
}

func gapsText(r Entry) string {
	if r.Gaps == 0 || r.OldestGap == nil {
		return ""
	}
	oldest := r.OldestGap.At.Local().Format("Mon 2 Jan 15:04")
	if r.Gaps == 1 {
		return "1 run to catch up, " + oldest
	}
	return fmt.Sprintf("%s runs to catch up, the oldest %s", GapCount(r.Gaps), oldest)
}

func gapsReason(r Entry) Reason {
	text := gapsText(r)
	if text == "" {
		return Reason{}
	}
	return Reason{Target: Target{Hook: r.Name, Section: r.Section, Run: r.OldestGap.Run, Gaps: true}.Aimed(""), Health: HealthAttention, Text: r.Name + ": " + text}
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

func running(r Entry, now time.Time) bool {
	run := r.LastRun
	return run != nil && run.Outcome == OutcomeRunning && !stuck(*run, now)
}

func busy(s *Status) bool {
	return slices.ContainsFunc(s.Entries, func(r Entry) bool { return r.Running }) ||
		slices.ContainsFunc(s.Remotes, func(r Remote) bool { return r.Busy })
}

func stuck(run Run, now time.Time) bool {
	if run.Deadline != nil {
		return now.Sub(*run.Deadline) > StuckGrace
	}
	return now.Sub(run.StartedAt) > MaxRunDuration
}

func whyUnhealthy(r Entry, now time.Time) Reason {
	why := Reason{Target: Target{Hook: r.Name, Section: r.Section}.Aimed(""), Health: HealthError}
	if len(r.Problems) > 0 {
		why.Text, why.Detail = r.Name+" can't run", texts(r.Problems)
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
	switch {
	case run.Outcome == OutcomeRunning && stuck(*run, now):
		why.Text, why.Detail = r.Name+" is stuck", "Its run is still going past its deadline."
	case run.Outcome.Health() == HealthError:
		why.Text, why.Detail, why.Failed = r.Name+" "+run.Outcome.Said(), run.Reason, true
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

func MarkInterrupted(path string, now time.Time, mark func(name string, run Run) bool) (map[string]Run, error) {
	marked := map[string]Run{}
	err := update(path, now, func(s *Status) {
		for i := range s.Entries {
			if run := s.Entries[i].LastRun; run != nil && (run.Outcome == OutcomeRunning || run.Outcome == OutcomeQueued) && mark(s.Entries[i].Name, *run) {
				fin := now
				run.Reason = "interrupted: the scheduler stopped during the run"
				if run.Outcome == OutcomeQueued {
					run.Reason = "interrupted: the scheduler stopped while the run waited for its turn"
				}
				run.FinishedAt, run.Outcome = &fin, OutcomeFailed
				marked[s.Entries[i].Name] = *run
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
	sort.Slice(s.Entries, func(i, j int) bool { return s.Entries[i].Name < s.Entries[j].Name })
	if s.Entries == nil {
		s.Entries = []Entry{}
	}
	s.SchemaVersion, s.UpdatedAt = SchemaVersion, now
	for i := range s.Entries {
		s.Entries[i].settle(now)
	}
	s.Health, s.Reasons = assess(s, now)
	s.Summary = summary(s.Health)
	s.Busy = busy(s)
}
