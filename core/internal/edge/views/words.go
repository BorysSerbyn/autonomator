package views

import (
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type wording struct {
	onEvents      bool
	problemsTitle string
}

var (
	clockWording = wording{problemsTitle: "Can't schedule"}
	eventWording = wording{onEvents: true, problemsTitle: "Can't run"}
)

func wordingOf(section string) wording {
	if section == edge.EventNouns {
		return eventWording
	}
	return clockWording
}

const (
	streamFileTitle  = "Stream file"
	streamHooksTitle = "Hooks listening"
	streamTrustNote  = "Turning on a hook that listens to it trusts it too; Turn On trusts it alone."
)

func (w wording) said(h hookWording) hookSaid {
	out := hookSaid{accessTitle: "What it can reach", fileTitle: "Routine file",
		turnOnNote: "Trusting it lets it run for real with what's listed above. Dry runs never need it."}
	if h.program {
		out.accessTitle, out.fileTitle = "What it runs", "Program file"
		out.turnOnNote = "Trusting it lets this executable run, dry runs included."
	}
	if !w.onEvents {
		out.about = h.description
		if h.schedule != "" {
			out.about = strings.TrimSpace(out.about + " Runs: " + h.schedule + ".")
		}
		return out
	}
	out.about = strings.TrimSpace(h.description + " It runs when " + h.on + ".")
	out.fireNote = "A dry run intercepts its writes, and needs no trust."
	if h.program {
		out.fireNote = "A program hook needs trusting even for a dry run."
		return out
	}
	out.fileTitle, out.batchText = "Prompt file", "One run per event."
	if h.batch {
		out.batchText = "One run gets every event that waited for it."
	}
	return out
}

func (w wording) listText(schedule, when string) string {
	if w.onEvents {
		return when
	}
	if schedule == "" {
		return "No schedule"
	}
	return schedule
}

const noNextRun = "None"

const triggerTitle = "When it runs"

func memoriesText(name string) string {
	return "What " + name + "'s runs are given to remember, besides the ones every " + edge.ClockNoun + " gets."
}

const backendDefault = "The backend's default"

func readOnlyNote(name string) string {
	return "Read-only: the app's copy. Update it from a terminal (`" + product.Command + " " + edge.Tree + " update " + name + " --from <file>`)."
}

func sampleEvent(on *hooks.On) string {
	kind := "example"
	if on != nil && on.Type != "" {
		kind = on.Type
	}
	return "{\n  \"id\": \"sample-1\",\n  \"type\": \"" + kind + "\",\n  \"data\": {}\n}"
}

const trustAndTurnOn = "Trust and Turn On"

func (w wording) help(action string, trusted bool) string {
	switch {
	case action == "turn-on" && w.onEvents && trusted:
		return "Turn it on again: it runs on its events"
	case action == "turn-on" && w.onEvents:
		return "Review what it does and what tells it, then turn it on"
	case action == "turn-on" && trusted:
		return "Run it on its schedule again"
	case action == "turn-on":
		return "Review what it can reach, then turn it on"
	case action == "pause" && w.onEvents:
		return "Turn it off: it no longer runs on its events"
	case action == "pause":
		return "Stop running it on its schedule"
	case action == "resume" && w.onEvents:
		return "Turn it on again: it runs on its events"
	case action == "resume":
		return "Run it on its schedule again"
	}
	return ""
}

var streamHelps = map[string]string{
	"turn-on": "Trust it: turning on a hook that listens to it trusts it too; this trusts it alone",
	"pause":   "Stop it: the hooks listening hear nothing until it's resumed",
	"resume":  "Run it again",
}

func streamListeners(names []string) (listText, hooksText string) {
	switch len(names) {
	case 0:
		return "No hook listens", "No hook listens to it, so it doesn't run."
	case 1:
		return "Heard by " + names[0], "1 hook"
	}
	return "Heard by " + strings.Join(names, ", "), fmt.Sprintf("%d hooks", len(names))
}

func eventListeners(names []string) string {
	if len(names) == 0 {
		return "No hook acts on it"
	}
	return "Heard by " + strings.Join(names, ", ")
}

func trustedTooText(called, name, of string) string {
	switch called {
	case "stream":
		return "Its stream, " + name + ", is trusted with it: it's what tells " + of + " something happened."
	case "app":
		return "Its app, " + name + ", is trusted with it: its scripts check whether it's running, start it and stop it."
	}
	return "Its " + called + ", " + name + ", is trusted with it."
}

func Sections() []Section {
	stale := func(s Section) Section {
		s.StaleTitle, s.StaleText = "Not responding", "The scheduler isn't updating its status, so what's shown may be out of date."
		return s
	}
	return []Section{
		stale(Section{Name: edge.Tree, Noun: edge.Noun, Title: edge.Titles,
			Subtitle: "Prompts and programs run on a schedule, or when something happens.",
			Empty:    "No " + edge.Tree + " installed.", ErrorTitle: "Couldn't read the " + edge.Tree,
			Footer:     "Add one, or a stream, from a terminal: `" + product.Command + " guide " + edge.Tree + "` says how.",
			TurnOnHelp: "Turn it on: it has nothing new to trust", ReviewHelp: "Review it, then turn it on"}),
		stale(Section{Name: "streams", Noun: "stream", Title: "Streams", Empty: "No streams.", ErrorTitle: "Couldn't read the streams"}),
		stale(Section{Name: "notifications", Noun: "notification", Title: "Notifications",
			Subtitle:   "Everything the app, your " + edge.ClockNouns + " and your " + edge.EventNouns + " told you, newest first.",
			EmptyTitle: "No notifications", Empty: "What the app, your " + edge.ClockNouns + " and your " + edge.EventNouns + " tell you shows here.",
			ErrorTitle: "Couldn't read the notifications",
			Filters: []SectionFilter{
				{Filter: "waiting", Title: "Needs acknowledgement", EmptyTitle: "All caught up", Empty: "Nothing needs acknowledgement."},
				{Filter: "system", Title: "System", EmptyTitle: "No system notifications", Empty: "What the app itself tells you (a run that failed, an update) shows here."},
				{Filter: "run", Title: edge.ClockTitles + " & " + edge.EventNouns, EmptyTitle: "No notifications from " + edge.ClockNouns + " or " + edge.EventNouns,
					Empty: "What a " + edge.ClockNoun + " or " + edge.EventNoun + " tells you in its run shows here."},
			}}),
	}
}

var actionLabels = map[string]string{
	"run": "Run Now", "dry-run": "Dry Run", "stop": "Stop", "review": "Review", "turn-on": "Turn On", "pause": "Pause",
	"resume": "Resume", "logs": "Logs", "report": "Report a Problem", "fire": "Fire…", "fire-dry-run": "Dry Run…",
	"sign-in": "Sign In", "catch-up": "Catch Up", "dismiss": "Dismiss", "edit": "Edit…", "delete": "Delete…", "memories": "Memories",
	"allow": "Allow…", "open": "Open", "show": "Open…", "trust": "Review and Trust…", "install": "Install", "connect": "Connect",
}

const reviewedTurnOnLabel = "Turn On…"

func deleteText(program bool) string {
	if program {
		return "Its copy, settings, trust and secrets are deleted. Its run history and data folder are kept."
	}
	return "Its file, settings, trust and memories are deleted. Its run history is kept."
}

const streamDeleteText = "Its copy, settings, trust, secrets and state are deleted. The " + edge.EventNouns + " listening to it stay, and hear nothing."

const openHelp = "Open the app in the background"

var setupGroups = map[string]string{
	engine.StepTemplates: "Templates", engine.StepBackend: "Model backend", engine.StepUsage: "Plan usage", engine.StepMCP: "Claude Code",
	engine.StepFix: "Routines to fix", engine.StepSignIn: "Sign-ins", engine.StepTurnOn: "Turn on routines", engine.StepApp: "Apps to keep running",
	engine.StepPermission: "Permissions", engine.StepData: "Data",
}

var singleSetupGroups = map[string]bool{engine.StepTemplates: true, engine.StepBackend: true, engine.StepUsage: true, engine.StepMCP: true}

func setupProgress(step string, done, of int) string {
	switch step {
	case engine.StepFix:
		switch left := of - done; left {
		case 0:
			return "All fixed"
		case 1:
			return "1 to fix"
		default:
			return fmt.Sprintf("%d to fix", left)
		}
	case engine.StepSignIn:
		return fmt.Sprintf("%d of %d signed in", done, of)
	case engine.StepTurnOn:
		return fmt.Sprintf("%d of %d on", done, of)
	case engine.StepApp:
		return fmt.Sprintf("%d of %d running", done, of)
	case engine.StepPermission:
		return fmt.Sprintf("%d of %d allowed", done, of)
	}
	return fmt.Sprintf("%d of %d done", done, of)
}

type hookWording struct {
	program     bool
	description string
	schedule    string
	on          string
	batch       bool
}

type hookSaid struct {
	accessTitle, fileTitle, turnOnNote, about, fireNote, batchText string
}
