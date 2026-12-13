package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
)

type HookFolder interface {
	Prompts() string
	Programs() string
	Path(name string) string
	Exists(name string) bool
	Load() (*programs.Set[hooks.Hook], error)
	Write(name, from string, raw []byte, replace bool) (hooks.Hook, error)
	Delete(name string) (string, error)
	Add(name, from string, replace bool) (hooks.Hook, error)
}

type HookFiles struct {
	Parse         func(name, path, source string) (hooks.Hook, error)
	Folder        func(dir string, onEvents bool) HookFolder
	Partials      func(dir string) (*prompts.Set, error)
	ProgramFile   string
	ProgramFileIn func(dir string) string
}

var hookFiles HookFiles

func UseHookFiles(f HookFiles) { hookFiles = f }
