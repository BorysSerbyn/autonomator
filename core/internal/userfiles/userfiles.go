package userfiles

import (
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
)

type Readers struct {
	Hooks       func(dir string) (hooks.Folder, error)
	BrokenHooks hooks.Stored
	Hook        func(name, path, text string) (hooks.Definition, error)

	HookFiles []string
}

type Writer struct {
	Write  func(dir, name, from string, raw []byte, replace bool) (string, error)
	Delete func(dir, name string) (string, error)
}

type Writers struct{ Hooks, Streams, Apps Writer }
