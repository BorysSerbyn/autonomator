package engine

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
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

type Words struct {
	Tree, Noun, Titles    string
	ClockNoun, ClockNouns string
	EventNoun, EventNouns string
}

var said Words

var (
	clockWords = storeWords{dataDir: "program-data", secret: "program", descFiles: []string{ClockProgramFile, ProgramFile}}
	hookWords  = storeWords{dataDir: "hook-data", secret: "hook", descFiles: []string{HookFile, HookPrompt}, onEvents: true}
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

func eventFiles(l Layout) HookFolder { return hookWords.files(l) }

func templateKind(h hooks.Hook) string {
	switch {
	case h.On != nil:
		return said.EventNoun
	case h.Program != nil:
		return "program"
	}
	return said.ClockNoun
}

func (l Layout) Automations() string { return l.in("automations") }

func (l Layout) HookLock(hook string) string {
	return filepath.Join(l.Locks(), "routine-"+hook+".lock")
}

func ErrOnEventsFromAFile() error {
	return errors.New("one on a stream's events acts on outside data: it's added and changed from its file's path, in a terminal (`" +
		product.Command + " " + said.Tree + " create <name> --from <path>`)")
}

func (w storeWords) deletedText(name, path, data string) string {
	switch {
	case w.onEvents:
		return fmt.Sprintf("Deleted the %s %s and its settings.", w.storeNoun, name)
	case filepath.Ext(path) == prompts.Ext:
		return fmt.Sprintf("Deleted %s (%s) and its settings.", name, path)
	}
	return fmt.Sprintf("Deleted the program %s and its settings (its data folder %s is kept).", name, data)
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
