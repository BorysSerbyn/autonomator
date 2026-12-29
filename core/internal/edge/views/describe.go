package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
)

var described = map[string]string{
	"providers.<name>.model, which also runs every model not named for its protocol; else the prompt's own":                                edge.Fill("providers.<name>.model, which also runs every model not named for its protocol; else the {Noun}'s own"),
	"The provider your prompts run on, by its name: claude-code, codex, or a model API of your own (`providers list` names those set up).": edge.Fill("The provider your {Nouns} run on, by its name: claude-code, codex, or a model API of your own (`providers list` names those set up)."),
	"The model prompts run on with it: its name on that API (e.g. claude-sonnet-5-5, gpt-5.5, qwen3:8b). It replaces the model a prompt names, unless that's one named for the API's protocol (anthropic/<model> on Anthropic's API; openai/<model> on any other, so a model whose name has a slash is written openai/org/model, e.g. openai/hf.co/org/model). Empty: each prompt's own.": edge.Fill("The model {Nouns} run on with it: its name on that API (e.g. claude-sonnet-5-5, gpt-5.5, qwen3:8b). It replaces the model an {Noun} names, unless that's one named for the API's protocol (anthropic/<model> on Anthropic's API; openai/<model> on any other, so a model whose name has a slash is written openai/org/model, e.g. openai/hf.co/org/model). Empty: each {Noun}'s own."),
	"Notify me when a prompt, program or stream turns red, once until it's well again (clicking one opens what it's about: the run, if it's about one).":                                                                                              edge.Fill("Notify me when an {Noun} or stream turns red, once until it's well again (clicking one opens what it's about: the run, if it's about one)."),
	"Keep open the apps that prompts, programs and streams need (iMCP, say): the daemon runs an app's start script when it isn't running and something that's on needs it. Off, a closed one stays closed until a run opens the apps it needs first.": edge.Fill("Keep open the apps that {Nouns} and streams need (iMCP, say): the daemon runs an app's start script when it isn't running and something that's on needs it. Off, a closed one stays closed until a run opens the apps it needs first."),
	"Install new releases by themselves, as soon as nothing is running (the daemon checks every hour). A notification says when one is installed, or failed.":                                                                                         edge.Fill("Install new releases by themselves, as soon as no {Noun} is running (the daemon checks every hour). A notification says when one is installed, or failed."),
	"How much each prompt's memories may hold: what each of its runs gets, kept small. Past it, `memory add` asks to compact first.":                                                                                                                  edge.Fill("How much each {Noun}'s memories may hold: what each of its runs gets, kept small. Past it, `memory add` asks to compact first."),
	"Whether it runs on its schedule.":      edge.Fill("Whether the {ClockNoun} runs on its schedule."),
	"Whether it runs when its events come.": edge.Fill("Whether the {EventNoun} runs when its events come."),
	"At most this many runs in any hour; an event past it is dropped. One due to run more than three times its rate in an hour (its action triggering it, say) is paused.":                                                                                                     edge.Fill("At most this many runs in any hour; an event past it is dropped. A {EventNoun} due to run more than three times its rate in an hour (its action triggering it, say) is paused."),
	"Folder the run works in (agent CLI backends), with its project instructions added to the prompt's (CLAUDE.md on claude-code, AGENTS.md on codex). Without one, runs work in an empty temporary folder, or, with session save, in an empty folder of its own that's kept.": edge.Fill("Folder the run works in (agent CLI backends), with its project instructions added to the {Noun}'s (CLAUDE.md on claude-code, AGENTS.md on codex). Without one, runs work in an empty temporary folder, or, with session save, in an empty folder of the {Noun}'s own that's kept."),
	"save keeps the agent CLI session and records its ID, folder and backend with the run, so it can be resumed from that folder with that backend's CLI (its folder, or one of its own when it has none); discard leaves nothing behind.":                                     edge.Fill("save keeps the agent CLI session and records its ID, folder and backend with the run, so it can be resumed from that folder with that backend's CLI (the {Noun}'s folder, or one of its own when it has none); discard leaves nothing behind."),
	"queue waits for other queued runs (one at a time on this device, whichever goes stale soonest first); parallel runs alongside them. Runs of one prompt never overlap either way.":                                                                                         edge.Fill("queue waits for other queued runs (one at a time on this device, whichever goes stale soonest first); parallel runs alongside them. An {Noun} never overlaps itself either way."),
	"Whether the stream runs (while something that's on listens to it).":                                       edge.Fill("Whether the stream runs (while a {EventNoun} that's on listens to it)."),
	"Values that differ per person or project, each a setting of its own (its params.<name>); see Parameters.": edge.Fill("Values that differ per person or project, each a setting of the {Noun} (" + automations.Key("<name>", "params.<param>") + "); see Parameters."),
}

func Describe(description string) string {
	if worded, ok := described[description]; ok {
		return worded
	}
	return description
}
