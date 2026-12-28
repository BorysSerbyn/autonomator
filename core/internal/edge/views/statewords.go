package views

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

const (
	theLastTick  = "stream:the clock: ticked"
	theTickSaid  = "the clock's last tick"
	theLogOf     = "the log of "
	itsStream    = "its stream"
	streamFails  = "whether its stream fails"
	placeOnClock = "clockPlace"
)

var stateWords = map[string]string{
	"runs":              "its runs",
	"inFlight":          "what it's running now",
	"paused":            "whether it's paused",
	"definition":        "what's in its file",
	"unloaded":          "why its file doesn't load",
	"taken":             "whether its file was taken in",
	"fileGone":          "whether its file is gone",
	"trusted":           "what I trusted",
	"gaps":              "its gaps",
	placeOnClock:        "how far it got on its schedule",
	"folderIs":          "whether its folder is there",
	"ping":              "its ping address",
	"waiting":           "what I haven't acknowledged",
	"unfiled":           "runs it couldn't file",
	"how its hooks ran": "how its hooks ran",
	"stuck":             "which hooks are stuck",
	"lines":             "what it needs",
	"running":           "whether it's running",
	"claims":            "who's using it",
	"reach":             "whether it can be reached",
	"unmoved":           "whether it stands still",
	"opened":            "its log",
	"reading":           "what was read of it",
	"read":              "what was read of it",
	"outdated":          "whether that's out of date",
	"usage":             "its usage",
	"unspent":           "spend it couldn't save",
	"content":           "what's in it",
	"newer":             "whether a newer version wrote it",
	"attempt":           "the last try to update",
	"why":               "why one couldn't be saved",
	"what exists":       "what exists",
	"that it began":     "whether it began",
	"that it started":   "whether it started",
	"heardAll":          "whether all was heard once",
}

var heardElsewhere = map[string]string{"config: content": "the settings"}

var firstSaid = []string{"runs", "inFlight", "paused", "definition", "unloaded", "taken"}

var stateOfKind = map[string]string{
	remotePrefix: "what was last heard of it",
	"sign-in":    "whether it's signed in",
	"permission": "whether it's granted",
}

func thingAndPart(name string) (thing, part string) {
	at := strings.LastIndex(name, ": ")
	return name[:at], name[at+2:]
}

func stateWord(piece string, heardWith []string) string {
	if piece == theLastTick {
		return theTickSaid
	}
	thing, part := thingAndPart(piece)
	kind, _, _ := strings.Cut(thing, ":")
	switch said, known := stateWords[part]; {
	case part == "state" && stateOfKind[kind] != "":
		return stateOfKind[kind]
	case known:
		return said
	case strings.HasPrefix(part, theLogOf):
		return streamFails
	case slices.Contains(heardWith, thing+": "+theLogOf+part):
		return itsStream
	}
	return part
}

func stateWordsOf(facts []engine.EvaluatorFacts) map[string]string {
	said := map[string]string{}
	for _, e := range facts {
		for _, piece := range e.State {
			if said[piece] == "" {
				said[piece] = stateWord(piece, e.State)
			}
		}
	}
	return said
}
