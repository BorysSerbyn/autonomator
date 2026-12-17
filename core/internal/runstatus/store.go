package runstatus

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Next(was, s *Status, now, validUntil time.Time) *Status {
	if was == nil {
		was = &Status{}
	}
	s.ValidUntil = was.ValidUntil
	s.settle(was.UpdatedAt)
	before, _ := json.Marshal(was)
	if after, _ := json.Marshal(s); string(before) != string(after) {
		s.UpdatedAt = now
	}
	s.ValidUntil = &validUntil
	return s
}

func Settled(s *Status) *Status {
	s.settle(time.Time{})
	return s
}

func (s *Status) Until(validUntil time.Time) *Status {
	c := *s
	c.ValidUntil = &validUntil
	return &c
}

func (s *Status) settle(now time.Time) {
	slices.SortFunc(s.Entries, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.rank(), b.rank()), cmp.Compare(a.Remote, b.Remote), cmp.Compare(a.Name, b.Name))
	})
	if s.Entries == nil {
		s.Entries = []Entry{}
	}
	s.SchemaVersion, s.UpdatedAt, s.Health = SchemaVersion, now, s.verdict()
	s.Busy = slices.ContainsFunc(s.Entries, func(r Entry) bool { return r.Running })
}

func (s *Status) verdict() Health {
	worst := HealthNone
	for _, why := range s.Reasons {
		if why.Health == HealthError {
			return HealthError
		}
		worst = HealthAttention
	}
	if worst == HealthNone && (slices.ContainsFunc(s.Entries, func(e Entry) bool { return e.Enabled && e.Remote == "" }) ||
		slices.ContainsFunc(s.Remotes, func(r Remote) bool { return r.Health == HealthOK })) {
		return HealthOK
	}
	return worst
}

func (s *Status) Own() *Status {
	own := *s
	own.Remotes, own.Reasons = nil, slices.DeleteFunc(slices.Clone(s.Reasons), func(why Reason) bool { return why.Remote != "" })
	own.Entries = slices.DeleteFunc(slices.Clone(s.Entries), func(e Entry) bool { return e.Remote != "" })
	own.Health = own.verdict()
	return &own
}

func (r Entry) rank() int {
	switch {
	case r.Running:
		return 0
	case r.Health == HealthError, r.Health == HealthAttention:
		return 1
	}
	return 2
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

type Facts struct {
	Hooks map[string]Ran
}

func (f *Facts) Ran(name string) Ran {
	if f == nil {
		return Ran{}
	}
	return f.Hooks[name]
}

func GapsOf(gaps []Gap) (int, *Gap) {
	if len(gaps) == 0 {
		return 0, nil
	}
	oldest := gaps[0]
	return len(gaps), &oldest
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

func RemoteDown(r Remote, now time.Time) said.Text {
	since := words.Soon(r.Since, now)
	switch {
	case r.State == RemoteUnreachable:
		return said.F("%s can't be reached (since %s)", r.Name, since)
	case r.State == RemoteIncompatible:
		return said.F("%s runs an incompatible version (since %s)", r.Name, since)
	case r.State != RemoteConnected:
		return said.T(r.Name + " isn't connected")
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
	why.Text, why.Detail, why.Setup, why.Target = remote+": "+why.Text, doneOn(remote, why.Detail), false, why.onRemote(remote)
	return why
}

func (r Entry) OnRemote(remote string, connected bool) Entry {
	r.Remote, r.Name, r.Target, r.Running = remote, remote+":"+r.Name, r.Target.onRemote(remote), r.Running && connected
	r.Problems = slices.Clone(r.Problems)
	for i, p := range r.Problems {
		r.Problems[i].Fix, r.Problems[i].Setup = doneOn(remote, p.Fix), false
	}
	if r.LastRun != nil {
		run := *r.LastRun
		run.ID, run.Hook = qualified(remote, run.ID), qualified(remote, run.Hook)
		r.LastRun = &run
	}
	return r
}

func (t Target) onRemote(remote string) Target {
	t.Remote = remote
	if t.Action == "show-setup" {
		t.Action = "show-remotes"
	}
	t.Hook, t.Run, t.Stream = qualified(remote, t.Hook), qualified(remote, t.Run), qualified(remote, t.Stream)
	return t
}

func doneOn(remote, fix string) string {
	if fix == "" {
		return ""
	}
	return "on " + remote + ": " + fix
}

func qualified(remote, name string) string {
	if name == "" {
		return ""
	}
	return remote + ":" + name
}

func Normalized(r Remote) Remote {
	if r.State == RemoteConnected {
		r.LastSeen = nil
	}
	if r.Down() {
		r.Health, r.Reasons = HealthError, nil
	}
	return r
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
