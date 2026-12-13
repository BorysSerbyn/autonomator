package engine

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"
)

type storeWords struct {
	storeName, storeNoun string
	shown                runstatus.Shown
	dataDir, secret      string
	descFiles            []string
	onEvents             bool
	problemsTitle        string
}

var (
	clockWords = storeWords{storeName: vocabulary.ClockNouns, storeNoun: vocabulary.ClockNoun, shown: runstatus.Shown{Section: vocabulary.ClockNouns, SectionTitle: vocabulary.ClockTitle, Noun: vocabulary.ClockNoun, Icon: vocabulary.ClockNoun},
		dataDir: "program-data", secret: "program", descFiles: []string{hooks.ProgramFile, ClockProgramFile, ProgramFile}, problemsTitle: "Can't schedule"}
	hookWords = storeWords{storeName: vocabulary.EventNouns, storeNoun: vocabulary.EventNoun, shown: runstatus.Shown{Section: vocabulary.EventNouns, SectionTitle: vocabulary.EventTitle, Noun: vocabulary.EventNoun, Icon: vocabulary.EventNoun},
		dataDir: "hook-data", secret: "hook", descFiles: []string{hooks.ProgramFile, HookFile, HookPrompt}, onEvents: true, problemsTitle: "Can't run"}
)

const (
	ClockProgramFile = "routine.yaml"
	ProgramFile      = "program.yaml"
	HookFile         = "hook.yaml"
	HookPrompt       = "hook.prompt"
)

func signInKind(storeName, noun string) string {
	if storeName == clockWords.storeName {
		return "program"
	}
	return noun
}

func eventFiles(l Layout) hooks.Store { return hookWords.files(l) }

func templateKind(h hooks.Hook) string {
	switch {
	case h.On != nil:
		return vocabulary.EventNoun
	case h.Program != nil:
		return "program"
	}
	return vocabulary.ClockNoun
}

func (l Layout) Automations() string { return l.in(vocabulary.Tree) }

func (l Layout) HookLock(hook string) string {
	return filepath.Join(l.Locks(), vocabulary.ClockNoun+"-"+hook+".lock")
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

func (w storeWords) said(h hookWording) hookSaid {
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

func (w storeWords) listText(schedule, when string) string {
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

const automaticUpdates = "New releases install by themselves as soon as no " + vocabulary.ClockNoun + " or " + vocabulary.EventNoun + " is running. A notification tells you when one is installed."

func memoriesText(name string) string {
	return "What " + name + "'s runs are given to remember, besides the ones every " + vocabulary.ClockNoun + " gets."
}

var ErrOnEventsFromAFile = errors.New("one on a stream's events acts on outside data: it's added and changed from its file's path, in a terminal (`" +
	product.Command + " " + vocabulary.Tree + " create <name> --from <path>`)")

const backendDefault = "The backend's default"

func readOnlyNote(name string) string {
	return "Read-only: the app's copy. Update it from a terminal (`" + product.Command + " " + vocabulary.Tree + " update " + name + " --from <file>`)."
}

func sampleEvent(on *hooks.On) string {
	kind := "example"
	if on != nil && on.Type != "" {
		kind = on.Type
	}
	return "{\n  \"id\": \"sample-1\",\n  \"type\": \"" + kind + "\",\n  \"data\": {}\n}"
}

const trustAndTurnOn = "Trust and Turn On"

func (w storeWords) help(action string, trusted bool) string {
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

const (
	streamFileTitle  = "Stream file"
	streamHooksTitle = "Hooks listening"
	streamTrustNote  = "Turning on a hook that listens to it trusts it too; Turn On trusts it alone."
)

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

type Section struct {
	Name       string          `json:"name" jsonschema:"enum=automations,enum=streams,enum=notifications" desc:"Name is the section's, as views' section says it."`
	Noun       string          `json:"noun" desc:"Noun is what one of its things is called (\"routine\", \"hook\",\n\"stream\"), for sentences such as a bug report's."`
	Title      string          `json:"title"`
	Subtitle   string          `json:"subtitle,omitempty"`
	EmptyTitle string          `json:"emptyTitle,omitempty" desc:"EmptyTitle heads Empty, when it has a title."`
	Empty      string          `json:"empty" desc:"Empty is what its list says with nothing in it."`
	ErrorTitle string          `json:"errorTitle" desc:"ErrorTitle heads why its list couldn't be read."`
	Footer     string          `json:"footer,omitempty" desc:"Footer is what its list says under it."`
	TurnOnHelp string          `json:"turnOnHelp,omitempty" desc:"TurnOnHelp and ReviewHelp are its list rows' turn-on tooltips: when\nthere's nothing new to trust, and when there is."`
	ReviewHelp string          `json:"reviewHelp,omitempty"`
	StaleTitle string          `json:"staleTitle" desc:"StaleTitle and StaleText say that the scheduler isn't updating its\nstatus, above its list."`
	StaleText  string          `json:"staleText"`
	Filters    []SectionFilter `json:"filters,omitempty" desc:"Filters are the ways its list can be narrowed, each with its own empty\nwords."`
}

type SectionFilter struct {
	Filter     string `json:"filter" jsonschema:"enum=waiting,enum=system,enum=run"`
	Title      string `json:"title"`
	EmptyTitle string `json:"emptyTitle"`
	Empty      string `json:"empty"`
}

func Sections() []Section {
	stale := func(s Section) Section {
		s.StaleTitle, s.StaleText = "Not responding", "The scheduler isn't updating its status, so what's shown may be out of date."
		return s
	}
	return []Section{
		stale(Section{Name: vocabulary.Tree, Noun: vocabulary.Noun, Title: vocabulary.Titles,
			Subtitle: "Prompts and programs run on a schedule, or when something happens.",
			Empty:    "No " + vocabulary.Tree + " installed.", ErrorTitle: "Couldn't read the " + vocabulary.Tree,
			Footer:     "Add one, or a stream, from a terminal: `" + product.Command + " guide " + vocabulary.Tree + "` says how.",
			TurnOnHelp: "Turn it on: it has nothing new to trust", ReviewHelp: "Review it, then turn it on"}),
		stale(Section{Name: "streams", Noun: "stream", Title: "Streams", Empty: "No streams.", ErrorTitle: "Couldn't read the streams"}),
		stale(Section{Name: "notifications", Noun: "notification", Title: "Notifications",
			Subtitle:   "Everything the app, your " + vocabulary.ClockNouns + " and your " + vocabulary.EventNouns + " told you, newest first.",
			EmptyTitle: "No notifications", Empty: "What the app, your " + vocabulary.ClockNouns + " and your " + vocabulary.EventNouns + " tell you shows here.",
			ErrorTitle: "Couldn't read the notifications",
			Filters: []SectionFilter{
				{Filter: "waiting", Title: "Needs acknowledgement", EmptyTitle: "All caught up", Empty: "Nothing needs acknowledgement."},
				{Filter: "system", Title: "System", EmptyTitle: "No system notifications", Empty: "What the app itself tells you (a run that failed, an update) shows here."},
				{Filter: "run", Title: vocabulary.ClockTitles + " & " + vocabulary.EventNouns, EmptyTitle: "No notifications from " + vocabulary.ClockNouns + " or " + vocabulary.EventNouns,
					Empty: "What a " + vocabulary.ClockNoun + " or " + vocabulary.EventNoun + " tells you in its run shows here."},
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

func (w storeWords) deletedText(name, path, data string) string {
	switch {
	case w.onEvents:
		return fmt.Sprintf("Deleted the %s %s and its settings.", w.storeNoun, name)
	case filepath.Ext(path) == prompts.Ext:
		return fmt.Sprintf("Deleted %s (%s) and its settings.", name, path)
	}
	return fmt.Sprintf("Deleted the program %s and its settings (its data folder %s is kept).", name, data)
}

func deleteText(program bool) string {
	if program {
		return "Its copy, settings, trust and secrets are deleted. Its run history and data folder are kept."
	}
	return "Its file, settings, trust and memories are deleted. Its run history is kept."
}

const streamDeleteText = "Its copy, settings, trust, secrets and state are deleted. The " + vocabulary.EventNouns + " listening to it stay, and hear nothing."

const openHelp = "Open the app in the background"

const (
	StepTemplates  = "templates"
	StepBackend    = "backend"
	StepFix        = "routine"
	StepSignIn     = "sign-in"
	StepTurnOn     = "turn-on"
	StepUsage      = "usage"
	StepMCP        = "mcp"
	StepApp        = "app"
	StepPermission = "permission"
	StepData       = "data"
)

var setupGroups = map[string]string{
	StepTemplates: "Templates", StepBackend: "Model backend", StepUsage: "Plan usage", StepMCP: "Claude Code",
	StepFix: "Routines to fix", StepSignIn: "Sign-ins", StepTurnOn: "Turn on routines", StepApp: "Apps to keep running",
	StepPermission: "Permissions", StepData: "Data",
}

var singleSetupGroups = map[string]bool{StepTemplates: true, StepBackend: true, StepUsage: true, StepMCP: true}

func setupProgress(step string, done, of int) string {
	switch step {
	case StepFix:
		switch left := of - done; left {
		case 0:
			return "All fixed"
		case 1:
			return "1 to fix"
		default:
			return fmt.Sprintf("%d to fix", left)
		}
	case StepSignIn:
		return fmt.Sprintf("%d of %d signed in", done, of)
	case StepTurnOn:
		return fmt.Sprintf("%d of %d on", done, of)
	case StepApp:
		return fmt.Sprintf("%d of %d running", done, of)
	case StepPermission:
		return fmt.Sprintf("%d of %d allowed", done, of)
	}
	return fmt.Sprintf("%d of %d done", done, of)
}

func (w storeWords) files(l Layout) hooks.Store {
	return hooks.Store{Dir: l.Automations(), Noun: vocabulary.Noun, OnEvents: w.onEvents}
}
