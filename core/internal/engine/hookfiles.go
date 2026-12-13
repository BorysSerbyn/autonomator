package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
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

type StreamFiles struct {
	Parse func(name, source string) (streams.Stream, error)
	In    func(dir string) programs.Folder[streams.Stream]
}

type AppFiles struct {
	Parse func(name, source string) (apps.ExternalApp, error)
	In    func(dir string) programs.Folder[apps.ExternalApp]
}

type PluginFiles struct {
	Read func(dir string) (plugins.Manifest, error)
}

var (
	hookFiles   HookFiles
	streamFiles StreamFiles
	appFiles    AppFiles
	pluginFiles PluginFiles
)

func UseFiles(h HookFiles, s StreamFiles, a AppFiles, p PluginFiles) {
	hookFiles, streamFiles, appFiles, pluginFiles = h, s, a, p
}
