package wire

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func Connect() { engine.UseHookFiles(HookFiles()) }

func HookFiles() engine.HookFiles {
	return engine.HookFiles{Parse: store.Parse, Partials: store.Partials, ProgramFile: store.ProgramFile, ProgramFileIn: store.ProgramFileIn,
		Folder: func(dir string, onEvents bool) engine.HookFolder { return store.Folder(dir, onEvents) }}
}
