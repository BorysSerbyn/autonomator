package views

import (
	"cmp"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Hook(f engine.HookFacts, now time.Time) HookView {
	v := hookView(f)
	Entry(&v.Entry)
	v.Summary = nodeSummary(f.Node)
	onEvents := v.Section == edge.EventNouns
	on := ""
	if v.On != nil {
		on = onText(*v.On, v.Expect)
	}
	said := hookSays(hookWording{onEvents: onEvents, program: v.Program != nil, description: v.Description, schedule: v.ScheduleText, on: on, batch: v.Batch})
	v.AccessTitle, v.FileTitle = said.accessTitle, said.fileTitle
	v.About, v.FireNote, v.BatchText = said.about, said.fireNote, said.batchText
	v.Extra = &said.extra
	v.ListText = listText(onEvents, v.ScheduleText, v.When)
	v.ReadOnlyNote = readOnlyNote(v.Name)
	if v.Actions.Has("memories") {
		v.MemoriesText = memoriesText(v.Name)
	}
	if onEvents {
		v.TriggerTitle = triggerTitle
		v.Tag = words.Capitalize(v.Called)
		v.SampleEvent = sampleEvent(v.On)
		v.Facts = append([]Fact{{Label: "Runs", Text: v.When}}, lastEvent(v.Dependencies, now)...)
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
	for i, d := range f.Dependencies {
		if d.Automation != nil {
			v.Dependencies[i].Automation = new(Hook(*d.Automation, now))
		}
	}
	wordRows(v.Dependencies)
	for i, ac := range v.Actions {
		v.Actions[i].Help = actionHelp(onEvents, ac.Name, v.Trusted)
		switch {
		case ac.Name == "turn-on" && ac.Review:
			v.Actions[i].Confirm = &Confirm{Title: turnsOn(ac.Name, v.Trusted), Text: said.turnOnNote}
		case ac.Name == "turn-on-all":
			v.Actions[i].Confirm = &Confirm{Title: turnsOn(ac.Name, v.Trusted), Text: "“" + turnsOn(ac.Name, v.Trusted) + "” also turns on " + listed(f.PausedBelow) + "."}
		case ac.Name == "delete":
			v.Actions[i].Confirm = &Confirm{Title: "Delete " + v.Name + "?", Text: deleteText(v.Program != nil)}
		}
	}
	return v
}

func fixedValues(f llm.Fixed) (out []Fact) {
	for argument, value := range f.Each {
		out = append(out, Fact{Label: argument, Text: value})
	}
	return out
}

func lastEvent(rows []DependencyRow, now time.Time) []Fact {
	for _, r := range rows {
		if r.Stream != nil && r.Stream.LastEventAt != nil {
			return []Fact{{Label: "Last event", Text: words.When(*r.Stream.LastEventAt, now)}}
		}
	}
	return nil
}

func wordRows(rows []DependencyRow) {
	for i, r := range rows {
		rows[i].Title = "Its " + r.Called + ", " + r.Name
	}
}
