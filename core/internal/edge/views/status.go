package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

var shownWords = map[string]runstatus.Shown{
	edge.ClockNouns: {Section: edge.ClockNouns, SectionTitle: edge.ClockTitle, Noun: edge.ClockNoun, Icon: edge.IconClock},
	edge.EventNouns: {Section: edge.EventNouns, SectionTitle: edge.EventTitle, Noun: edge.EventNoun, Icon: edge.IconBolt},
}

func Shown(s *runstatus.Shown) {
	if w, ok := shownWords[s.Section]; ok {
		*s = w
	}
}

func Aim(t *runstatus.Target) {
	switch t.Action {
	case "show-run":
		switch {
		case t.Run != "":
			t.Command = []string{"runs", "show", t.Run}
		case t.Review:
			t.Command = []string{edge.Tree, "trust", t.Hook, "--resume"}
		default:
			t.Command = []string{edge.Tree, "show", t.Hook}
		}
	case "show-stream":
		t.Command = []string{"streams", "show", t.Stream}
	}
}

func Entry(e *runstatus.Entry) {
	Shown(&e.Shown)
	Aim(&e.Target)
	entryWords(e)
}

func Status(s *runstatus.Status) *runstatus.Status {
	if s == nil {
		return nil
	}
	for i := range s.Entries {
		Entry(&s.Entries[i])
	}
	for i := range s.Reasons {
		reason(&s.Reasons[i])
	}
	for i := range s.Remotes {
		Remote(&s.Remotes[i])
	}
	if !s.ProblemSays.IsZero() {
		s.Problem, s.ProblemSays = Say(s.ProblemSays), said.Text{}
	}
	s.Summary = statusSummary(s.Health)
	return s
}
