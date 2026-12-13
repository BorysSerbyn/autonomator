package views

import (
	"cmp"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Hook(f engine.HookFacts, now time.Time) HookView {
	v := hookView(f)
	Entry(&v.Entry)
	w := wordingOf(v.Section)
	on := ""
	if v.On != nil {
		on = v.On.String()
	}
	said := w.said(hookWording{program: v.Program != nil, description: v.Description, schedule: v.ScheduleText, on: on, batch: v.Batch})
	v.ProblemsTitle, v.AccessTitle, v.FileTitle = w.problemsTitle, said.accessTitle, said.fileTitle
	v.About, v.FireNote, v.BatchText = said.about, said.fireNote, said.batchText
	v.ListText = w.listText(v.ScheduleText, v.When)
	v.ReadOnlyNote = readOnlyNote(v.Name)
	if v.Actions.Has("memories") {
		v.MemoriesText = memoriesText(v.Name)
	}
	if w.onEvents {
		v.TriggerTitle = triggerTitle
		v.Tag = words.Capitalize(v.Called)
		v.SampleEvent = sampleEvent(v.On)
		v.Facts = []Fact{{Label: "Runs", Text: v.When}, {Label: "Last event", Text: lastEvent(v.Dependencies, now)}}
	} else {
		v.NextRunText = noNextRun
		if v.NextRunAt != nil {
			v.NextRunText = words.When(*v.NextRunAt, now)
		}
		v.Facts = []Fact{{Label: "Schedule", Text: v.ListText}, {Label: "Next run", Text: v.NextRunText}}
		if v.Program == nil {
			v.ModelText = cmp.Or(v.AgentModel, v.Model)
			if v.ModelText == "" {
				v.ModelText, v.ModelDefault = backendDefault, true
			}
		}
	}
	wordRows(v.Dependencies, v.Name)
	for i, ac := range v.Actions {
		v.Actions[i].Help = w.help(ac.Name, v.Trusted)
		switch {
		case ac.Name == "turn-on" && ac.Review:
			v.Actions[i].Confirm = &Confirm{Title: trustAndTurnOn, Text: said.turnOnNote}
		case ac.Name == "delete":
			v.Actions[i].Confirm = &Confirm{Title: "Delete " + v.Name + "?", Text: deleteText(v.Program != nil)}
		}
	}
	return v
}

func Hooks(fs []engine.HookFacts, now time.Time) []HookView {
	out := make([]HookView, len(fs))
	for i, f := range fs {
		out[i] = Hook(f, now)
	}
	return out
}

func lastEvent(rows []DependencyRow, now time.Time) string {
	for _, r := range rows {
		if r.Stream != nil && r.Stream.LastEventAt != nil {
			return words.When(*r.Stream.LastEventAt, now)
		}
	}
	return noNextRun
}

func wordRows(rows []DependencyRow, of string) {
	for i, r := range rows {
		rows[i].Title = "Its " + r.Called + ", " + r.Name
		if r.TrustedToo {
			rows[i].TrustedTooText = trustedTooText(r.Called, r.Name, of)
		}
	}
}
