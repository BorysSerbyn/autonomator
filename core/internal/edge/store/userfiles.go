package store

import (
	"path/filepath"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"
)

func Readers() userfiles.Readers {
	return userfiles.Readers{
		Hooks:       func(dir string) (hooks.Folder, error) { return Automations{dir}.Load() },
		BrokenHooks: Scheduled,
		Hook:        Parse,
		Streams:     func(dir string) (*programs.Set[streams.Definition], error) { return StreamsIn(dir).Load() },
		Stream:      ParseStream,
		Apps:        func(dir string) (*programs.Set[apps.Definition], error) { return AppsIn(dir).Load() },
		App:         ParseApp,
		Plugin:      ReadPlugin,

		HookFiles:   append(slices.Clone(ProgramFiles), "hook.prompt"),
		StreamFiles: []string{StreamFile},
		AppFiles:    []string{AppFile},
	}
}

func Writers() userfiles.Writers {
	return userfiles.Writers{
		Hooks: userfiles.Writer{
			Write: func(dir, name, from string, raw []byte, replace bool) (string, error) {
				h, err := Automations{dir}.Write(name, from, raw, replace)
				return h.Path(), err
			},
			Delete: func(dir, name string) (string, error) { return Automations{dir}.Delete(name) },
		},
		Streams: folderWriter(StreamsIn, StreamFile),
		Apps:    folderWriter(AppsIn, AppFile),
	}
}

func folderWriter[T any](in func(dir string) programs.Folder[T], file string) userfiles.Writer {
	return userfiles.Writer{
		Write: func(dir, name, from string, raw []byte, replace bool) (string, error) {
			_, err := in(dir).Write(name, from, raw, replace)
			return filepath.Join(dir, name, file), err
		},
		Delete: func(dir, name string) (string, error) { return in(dir).Delete(name) },
	}
}
