package views

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

const (
	theTickSaid  = "the clock's last tick"
	theLogOf     = "the log of "
	itsStream    = "its stream"
	streamFails  = "whether its stream fails"
	placeOnClock = "place"
)

var stateWords = map[string]string{
	"runs":            "its runs",
	"jobs":            "what it's running now",
	"unwritten":       "what it just ran",
	"goesWith":        "which version of it is running",
	"paused":          "whether it's paused",
	"definition":      "what's in its file",
	"unloaded":        "why its file doesn't load",
	"taken":           "whether its file was taken in",
	"fileGone":        "whether its file is gone",
	"trusted":         "what I trusted",
	"items":           "what it still has to run",
	"what's due":      "what's due of it",
	placeOnClock:      "how far it got on its schedule",
	"folderIs":        "whether its folder is there",
	"circles":         "whether it relies on itself",
	"ping":            "its ping address",
	"waiting":         "what I haven't acknowledged",
	"unfiled":         "what of it couldn't be saved",
	"failed":          "which hooks failed",
	"stuck":           "which hooks are stuck",
	"lines":           "what it needs",
	"running":         "whether it's running",
	"claims":          "who's using it",
	"reach":           "whether it can be reached",
	"unmoved":         "whether it stands still",
	"opened":          "its log",
	"ended":           "whether it ended",
	"held":            "what of it waits",
	"blocked":         "whether it can update itself",
	"release":         "the latest release",
	"the notices":     "what was sent",
	"reading":         "what was read of it",
	"read":            "what was read of it",
	"outdated":        "whether that's out of date",
	"usage":           "its usage",
	"served":          "what its server has",
	"unspent":         "spend it couldn't save",
	"content":         "what's in it",
	"newer":           "whether a newer version wrote it",
	"converted":       "how converting it went",
	"cli":             "which version of its CLI is installed",
	"attempt":         "the last try to update",
	"why":             "why one couldn't be saved",
	"comesWith":       "what comes with the app",
	"what exists":     "what exists",
	"that it began":   "whether it began",
	"that it started": "whether it started",
	"heardAll":        "whether all was heard once",
}

var heardElsewhere = map[string]string{"config: content": "the settings"}

var firstSaid = []string{"runs", "jobs", "unwritten", "paused", "definition", "unloaded", "taken"}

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

func stateWordsOf(facts *engine.EvaluatorsFacts) map[string]string {
	said := map[string]string{facts.LastTick: theTickSaid}
	for _, e := range facts.Each {
		for _, piece := range e.State {
			if said[piece] == "" {
				said[piece] = stateWord(piece, e.State)
			}
		}
	}
	return said
}
