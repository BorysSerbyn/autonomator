package runstatus

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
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

func HealthOf(reasons []Reason, on bool) Health {
	if w := Worst(reasons); w != nil {
		return w.Health
	}
	if on {
		return HealthOK
	}
	return HealthNone
}

func Worst(reasons []Reason) *Reason {
	for i, why := range reasons {
		if why.Health == HealthError {
			return &reasons[i]
		}
	}
	if len(reasons) > 0 {
		return &reasons[0]
	}
	return nil
}

func (s *Status) verdict() Health {
	return HealthOf(s.Reasons, slices.ContainsFunc(s.Entries, func(e Entry) bool { return e.Enabled }))
}

func (s *Status) Own(waiting int) *Status {
	own := *s
	own.PendingAcknowledgements = waiting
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

func (r Ran) Busy() bool {
	return r.LastRun != nil && (r.LastRun.Outcome == OutcomeRunning || r.LastRun.Outcome == OutcomeQueued)
}

func (r Entry) Calm(now time.Time) said.Text {
	if run := r.LastRun; run != nil {
		switch run.Outcome {
		case OutcomeRunning:
			return said.T("Running since " + run.StartedAt.Local().Format("15:04"))
		case OutcomeQueued:
			if !run.ReasonSays.IsZero() {
				return capitalized(run.ReasonSays)
			}
			if run.Reason != "" {
				return capitalized(said.T(run.Reason))
			}
			return said.T("Waiting for its turn")
		}
	}
	summary := "Runs by hand"
	switch {
	case r.Stream != "":
		summary = "Waiting for events"
	case r.NextRunAt != nil:
		summary = "Next: " + words.Soon(*r.NextRunAt, now)
	}
	return said.T(summary)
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

func RemoteDown(r Remote, why string, now time.Time) said.Text {
	return said.F("can't reach %s (since %s): %s", r.Name, words.Soon(r.Since, now), why)
}

func RemoteFix(r Remote) said.Text {
	if r.State == RemoteIncompatible {
		return said.T("update " + product.Name + " here or on " + r.Name + ", so both speak the same protocol")
	}
	return said.T("run `ssh "+r.Destination+"` yourself to see why, then `", said.Cmd("remotes", "check", r.Name), "`")
}

func capitalized(t said.Text) said.Text {
	if len(t.Parts) > 0 && t.Parts[0].Text != "" {
		t.Parts = append([]said.Part{{Text: words.Capitalize(t.Parts[0].Text)}}, t.Parts[1:]...)
	}
	return t
}

func OnRemote(remote string, why Reason) Reason {
	why.Text, why.Fix, why.Setup, why.Target = remote+": "+why.Text, doneOn(remote, why.Fix), false, why.onRemote(remote)
	return why
}

func OnRemoteAll(remote string, whys []Reason) []Reason {
	out := make([]Reason, len(whys))
	for i, why := range whys {
		out[i] = OnRemote(remote, why)
	}
	return out
}

func (r Entry) OnRemote(remote string, connected bool) Entry {
	r.Remote, r.Name, r.Target, r.Running = remote, remote+":"+r.Name, r.Target.onRemote(remote), r.Running && connected
	r.Problems = OnRemoteAll(remote, r.Problems)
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
	last := r.LastRun
	switch {
	case last == nil:
	case last.Outcome == OutcomeRunning && stuck(*last, now):
		return said.T(r.Name + " is stuck: its run is still going past its deadline"), ""
	case last.Outcome != OutcomeRunning && last.Outcome.Health() == HealthError:
		return said.T(r.Name + " " + last.Outcome.Text()), last.ID
	}
	return said.Text{}, ""
}
