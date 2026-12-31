package views

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/automationslayout"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	runsIt, runsMissed, runsGaps = "run", "missed", "gaps"
	itsEvent, noneCame, askedFor = "its event", "none came", "asked for"
	offWhilePaused, alsoIfPaused = "off while it's paused", "also while it's paused"
	offInFull                    = "Off while it's paused"
	clockWithSeconds, clockAlone = time.TimeOnly, "15:04"
)

type atWork struct {
	*engine.AutomationsFacts
	now time.Time
}

func (w *atWork) model() *automationslayout.Model {
	m := &automationslayout.Model{Streams: w.streams(), Jobs: each(w.Jobs, w.job)}
	for _, a := range w.Each {
		m.Automations = append(m.Automations, w.automation(a))
	}
	if r := w.EndedLast; r != nil {
		m.EndedLast = &automationslayout.Ended{Of: r.Hook, At: r.FinishedAt.Local().Format(clockWithSeconds), Health: r.Outcome.Health()}
	}
	return m
}

func (w *atWork) streams() []*automationslayout.Stream {
	ticks := "It ticks every " + occurrence.TickEvery.String()
	each := []*automationslayout.Stream{{Name: engine.TheClock, Icon: edge.IconClock, Brings: "when it's time", Says: words.Uncapitalize(strings.TrimPrefix(ticks, "It ")), Hint: []string{ticks}}}
	for _, f := range slices.SortedFunc(slices.Values(w.Streams), func(a, b engine.StreamFacts) int { return cmp.Compare(a.Name, b.Name) }) {
		health, says := streamStands(f)
		if says == "" {
			says = "Its events"
		}
		each = append(each, &automationslayout.Stream{Name: f.Name, Icon: edge.IconWave, Brings: words.Uncapitalize(says), Says: words.Uncapitalize(says), Hint: []string{says}, Health: health})
	}
	return append(each,
		&automationslayout.Stream{Name: engine.WhatsAskedFor, Icon: edge.IconPerson, Brings: "every manual ask", Says: "every manual ask", ToAll: true,
			Hint: []string{"Run now, dry run, a sample event and extras come in here"}},
		&automationslayout.Stream{Name: engine.StateChanges, Icon: edge.IconLoop, Brings: "missed runs, gaps", Says: "what the app knows", ToAll: true,
			Hint: []string{"It says what changed in what the app knows, and an " + edge.Noun + " that missed a run looks for itself"}})
}

func (w *atWork) label(stream, event string) string {
	if event == "" {
		return "Any event"
	}
	for _, s := range w.Streams {
		for _, e := range s.Events {
			if s.Name == stream && e.Type == event && e.Label != "" {
				return words.Capitalize(e.Label)
			}
		}
	}
	return event
}

func (w *atWork) runs(a engine.AutomationAtWork) string {
	if a.On != nil {
		return w.label(a.On.Stream, a.On.Type)
	}
	return hookWhen(a.HookFacts)
}

func (w *atWork) automation(a engine.AutomationAtWork) *automationslayout.Automation {
	is := &automationslayout.Automation{Name: a.Name, Icon: edge.IconClock, Runs: w.runs(a), Stands: words.Capitalize(nodeSummary(a.Node)), Health: a.Node.Status.Health}
	if a.On != nil {
		is.Icon = edge.IconBolt
	}
	is.Hooks = []*automationslayout.Hook{
		{Key: runsIt, Icon: edge.IconBolt, Does: "run it", Triggers: w.setsOff(a),
			Returns: []string{"builds a job:", "· what it's for", "· how late it may start", "· what you asked for"},
			Says: []string{"It pushes the job to the dispatcher, and that's all it does", "What you asked for: whether it's a dry run, and its extras",
				"Not in the job: its prompt or program, folder, time limit and plugins. They're read when it starts"}},
		{Key: runsMissed, Icon: edge.IconHand, Does: "run what it missed", Folds: true, Triggers: changesHeard(a.RunMissed),
			Returns: []string{"a job if it missed one"},
			Says:    []string{"It isn't handed the event: it looks for itself, and mostly returns nothing", "A time or an event that never got its run, or an event that didn't come", offInFull}},
	}
	if len(a.RunGaps) > 0 {
		is.Hooks = append(is.Hooks, &automationslayout.Hook{Key: runsGaps, Icon: edge.IconHand, Does: "catch up on its gaps", Folds: true, Triggers: changesHeard(a.RunGaps),
			Returns: []string{"a job for the next gap"},
			Says:    []string{"Here only while a catch-up you asked for is going", "One gap at a time, the oldest first"}})
	}
	return is
}

func (w *atWork) setsOff(a engine.AutomationAtWork) (each []*automationslayout.Trigger) {
	var asked *automationslayout.Trigger
	for _, t := range a.RunIt {
		is := &automationslayout.Trigger{Key: itsEvent, Stream: t.Stream, LetsIn: w.runs(a), Below: []string{offWhilePaused}}
		switch {
		case t.Stream == engine.WhatsAskedFor:
			asked = manualAsk(a)
			continue
		case t.Stream != engine.TheClock:
			is.Says = []string{"Stream: " + t.Stream, "Event: " + cmp.Or(t.Event, "any"), "Lets in: every one, unless it comes too late", offInFull}
		case t.Event != "":
			is.Says = []string{"Stream: " + t.Stream, "Event: a tick, one every " + occurrence.TickEvery.String(), "Lets in: the tick that passes a time of its schedule",
				"Not after more than a minute away: then \"run what it missed\" has it", offInFull}
		default:
			is.Key, is.LetsIn = noneCame, "None came in time"
			is.Says = []string{"Stream: " + t.Stream, "Event: a tick", "Lets in: the first tick after that, if nothing came", offInFull}
			if e := a.Expect; e != nil {
				is.LetsIn = "None by " + strings.TrimPrefix(words.Uncapitalize(scheduleText(e.Schedule)), "at ")
				is.Says = slices.Insert(is.Says, 2, "Waits for it: "+e.Grace+" past that time")
			}
		}
		each = append(each, is)
	}
	if asked != nil {
		each = append(each, asked)
	}
	return each
}

func manualAsk(a engine.AutomationAtWork) *automationslayout.Trigger {
	is := &automationslayout.Trigger{Key: askedFor, Stream: engine.WhatsAskedFor, LetsIn: "A manual ask", Below: []string{"run now, dry run, more", alsoIfPaused}}
	ran, dry, extras := "Run now: whatever its schedule", "what it would write is only shown", "more instructions, for that run alone"
	catchUp, backfill := "not here, as each run replaces the last", "not here, as each run replaces the last"
	if p := a.Program; p != nil {
		if dry, extras = "it's told not to write, with --dry-run", "more arguments, for that run alone"; !p.Writes {
			dry = "as it is, since it doesn't write"
		}
	}
	if a.EachRun == settings.EachRunStandsAlone {
		catchUp = "its oldest gaps. It's remembered, and \"catch up on its gaps\" hands them over one at a time"
		backfill = "past days or times, which become gaps to catch up on"
	}
	if a.On != nil {
		is.Below[0] = "sample event and more"
		ran, dry, backfill = "Fire it: with a sample event, as it runs on events", dry+", for a sample event too", "not here, as past events aren't made up"
	}
	is.Says = []string{ran, "Dry run: " + dry, "Extras: " + extras, "Catch up: " + catchUp, "Backfill: " + backfill, "Also while it's paused, however often it ran"}
	return is
}

var whatChanged = map[string][]string{
	"":                {"what you asked of it", "Event: any change to the " + edge.Noun + " itself"},
	engine.ItTicked:   {"the clock's tick", "Event: the app took in a tick"},
	engine.ItsPlace:   {"its place on the clock", "Event: how far it got on its schedule"},
	engine.ItsJobs:    {"its jobs", "Event: one began to wait, began to run, or ended"},
	engine.ItsRuns:    {"its runs", "Event: its history has a new line, or one changed"},
	engine.ItsGaps:    {"its gaps", "Event: a run it should have had is found missing, or made up for"},
	engine.ItsUnfiled: {"if its history saves", "Event: its history couldn't be saved, or can again"},
}

func changesHeard(all []engine.TriggerFacts) (each []*automationslayout.Trigger) {
	for _, t := range all {
		_, part, _ := strings.Cut(t.Part, ": ")
		says, known := whatChanged[part]
		if !known {
			says = []string{part}
		}
		each = append(each, &automationslayout.Trigger{Key: cmp.Or(part, "itself"), Stream: t.Stream, LetsIn: says[0], Says: append([]string{"Stream: " + t.Stream}, says[1:]...)})
	}
	return each
}

var standings = map[string]automationslayout.Standing{engine.Running: automationslayout.Running, engine.Starting: automationslayout.Starting,
	engine.Queued: automationslayout.Queued, engine.Held: automationslayout.Held, engine.Over: automationslayout.Over}

func (w *atWork) job(j engine.JobFacts) *automationslayout.Job {
	is := &automationslayout.Job{Key: j.Of + " " + changeKey(j.Taken), Of: j.Of, Why: w.why(j), Stands: standings[j.Stands], Place: j.Place, Since: j.Came.Local().Format(clockAlone), Hook: runsIt, Trigger: itsEvent, Stream: engine.TheClock}
	if w.now.Sub(j.Taken) < engine.JobsComeInWithin {
		is.JustCame = j.Taken
	}
	switch j.SetOffBy {
	case engine.SetOffByHand:
		is.Trigger, is.Stream = askedFor, engine.WhatsAskedFor
	case engine.SetOffByNone:
		is.Trigger = noneCame
	case engine.SetOffByMissing:
		is.Hook, is.Trigger, is.Stream = runsMissed, "", engine.StateChanges
	case engine.SetOffByAGap:
		is.Hook, is.Trigger, is.Stream = runsGaps, "", engine.StateChanges
	case engine.SetOffByAnEvent:
		for _, a := range w.Each {
			if a.Name == j.Of && a.On != nil {
				is.Stream = a.On.Stream
			}
		}
	}
	if is.Trigger == "" {
		is.Says = append(is.Says, "Which change set it off isn't known: the hook isn't told, and looks for itself")
	}
	startsBy := "Starts by: any time, it's never too late"
	if !j.LateAfter.IsZero() {
		startsBy = "Starts by: " + w.clock(j.LateAfter)
	}
	switch is.Stands {
	case automationslayout.Running:
		is.Since, is.Knows = j.Runs.Since.Local().Format(clockAlone), w.knows(j)
		for _, k := range is.Knows {
			is.Says = append(is.Says, k.What+": "+k.Is)
		}
	case automationslayout.Starting:
		is.Since, is.Knows = "", []automationslayout.Known{{What: "Now", Is: cmp.Or(j.WaitsFor, "reads its file")}}
		is.Says = append(is.Says, "Now: "+is.Knows[0].Is, startsBy)
	case automationslayout.Held:
		is.Says = append(is.Says, "Held since: "+j.Came.Local().Format(clockWithSeconds), startsBy, "Held by the dispatcher: until the first job of "+j.Of+" ends, as it never runs twice at once", "Then: it's the next of its jobs")
	case automationslayout.Queued:
		is.Says = append(is.Says, "In the queue since: "+j.Came.Local().Format(clockWithSeconds), startsBy, "Its place: "+placeRule(j))
	}
	return is
}

func placeRule(j engine.JobFacts) string {
	switch {
	case j.SetOffBy == engine.SetOffByAGap:
		return "gaps go last"
	case j.LateAfter.IsZero():
		return "after everything that's due"
	}
	return "what would be too late soonest goes first"
}

func (w *atWork) knows(j engine.JobFacts) []automationslayout.Known {
	runs := "its prompt"
	if j.Runs.Executable != "" {
		runs = j.Runs.Executable
	}
	each := []automationslayout.Known{{What: "Runs", Is: runs}, {What: "Stops by", Is: w.clock(j.Runs.StopsBy)}}
	if len(j.Runs.Uses) > 0 {
		each = append(each, automationslayout.Known{What: "Uses", Is: strings.Join(j.Runs.Uses, ", ")})
	}
	if j.Runs.Folder != "" {
		each = append(each, automationslayout.Known{What: "Folder", Is: filepath.Base(filepath.Dir(j.Runs.Folder)) + "/" + filepath.Base(j.Runs.Folder)})
	}
	if j.DryRun {
		each = append(each, automationslayout.Known{What: "Dry run", Is: "writes nothing"})
	}
	return each
}

func (w *atWork) why(j engine.JobFacts) string {
	what := ""
	switch n := len(j.Events); {
	case n > 1:
		what = fmt.Sprintf("%d events", n)
	case n == 1:
		for _, a := range w.Each {
			if a.Name == j.Of && a.On != nil {
				what = w.label(a.On.Stream, j.Events[0])
			}
		}
	}
	switch j.SetOffBy {
	case engine.SetOffByHand:
		return asked(j)
	case engine.SetOffByNone:
		return "None came by " + w.clock(j.For)
	case engine.SetOffByMissing:
		if what != "" {
			return "Missed: " + words.Uncapitalize(what)
		}
		return "Missed at " + w.clock(j.For)
	case engine.SetOffByAGap:
		return "Its gap of " + j.For.Local().Format("2 January")
	case engine.SetOffByAnEvent:
		return cmp.Or(what, "An event")
	}
	return "For " + w.clock(j.For)
}

func asked(j engine.JobFacts) string {
	is := "Run now"
	switch sample := len(j.Events) > 0; {
	case j.DryRun && sample:
		is = "Dry run, sample event"
	case j.DryRun:
		is = "Dry run"
	case sample:
		is = "Fired with a sample event"
	}
	if j.Extra {
		is += ", with extras"
	}
	return is
}

func (w *atWork) clock(at time.Time) string {
	at = at.Local()
	if at.Format(time.DateOnly) == w.now.Local().Format(time.DateOnly) {
		return at.Format(clockAlone)
	}
	return at.Format("2 Jan ") + at.Format(clockAlone)
}
