package userfiles

import (
	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type Readers struct {
	Hooks       func(dir string) (hooks.Folder, error)
	BrokenHooks hooks.Stored
	Hook        func(name, path, text string) (hooks.Definition, error)
	Streams     func(dir string) (*programs.Set[streams.Definition], error)
	Stream      func(name, path, text string) (streams.Definition, error)
	Apps        func(dir string) (*programs.Set[apps.Definition], error)
	App         func(name, path, text string) (apps.Definition, error)
	Plugin      func(dir string) (plugins.Manifest, error)

	HookFiles, StreamFiles, AppFiles []string
}

type Writer struct {
	Write  func(dir, name, from string, raw []byte, replace bool) (string, error)
	Delete func(dir, name string) (string, error)
}

type Writers struct{ Hooks, Streams, Apps Writer }
