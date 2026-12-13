package engine

import (
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type storeWords struct {
	storeName, storeNoun string
	shown                runstatus.Shown
	dataDir, secret      string
	descFiles            []string
	onEvents             bool
}

var (
	clockWords = storeWords{storeName: "routines", storeNoun: "routine", shown: runstatus.Shown{Section: "routines"},
		dataDir: "program-data", secret: "program", descFiles: []string{ClockProgramFile, ProgramFile}}
	hookWords = storeWords{storeName: "hooks", storeNoun: "hook", shown: runstatus.Shown{Section: "hooks"},
		dataDir: "hook-data", secret: "hook", descFiles: []string{HookFile, HookPrompt}, onEvents: true}
)

const runnablesTree = "runnables"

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

func eventFiles(l Layout) HookFolder { return hookWords.files(l) }

func templateKind(h hooks.Hook) string {
	switch {
	case h.On != nil:
		return hookWords.storeNoun
	case h.Program != nil:
		return "program"
	}
	return clockWords.storeNoun
}

func (l Layout) Automations() string { return l.in("automations") }

func (l Layout) HookLock(hook string) string {
	return filepath.Join(l.Locks(), "routine-"+hook+".lock")
}

func ErrOnEventsFromAFile() error { return said.Err("on-events-from-a-file") }

func (w storeWords) deletedText(name, path, data string) said.Text {
	switch {
	case w.onEvents:
		return said.So("deleted", w.storeName, name)
	case filepath.Ext(path) == prompts.Ext:
		return said.So("deleted-prompt", name, path)
	}
	return said.So("deleted-program", name, data)
}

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

func (w storeWords) files(l Layout) HookFolder {
	return hookFiles.Folder(l.Automations(), w.onEvents)
}
