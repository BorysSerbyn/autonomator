package wire

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Connect() {
	engine.UseWords(Words())
	engine.UseFiles(HookFiles(), StreamFiles(), AppFiles(), PluginFiles())
	words.UseFill(edge.Fill)
	settings.FillWords()
	prompts.FillWords()
	memory.UseWords(memory.Words{Every: "every " + edge.ClockNoun, One: edge.ClockNoun, Flag: "--" + edge.ClockNoun})
	notifications.IconOf = edge.Icon
}

func HookFiles() engine.HookFiles {
	return engine.HookFiles{Parse: store.Parse, Partials: store.Partials, ProgramFile: store.ProgramFile, ProgramFileIn: store.ProgramFileIn,
		Folder: func(dir string, onEvents bool) engine.HookFolder { return store.Folder(dir, onEvents) }}
}

func StreamFiles() engine.StreamFiles {
	return engine.StreamFiles{Parse: store.ParseStream, In: store.StreamsIn}
}

func AppFiles() engine.AppFiles { return engine.AppFiles{Parse: store.ParseApp, In: store.AppsIn} }

func PluginFiles() engine.PluginFiles { return engine.PluginFiles{Read: store.ReadPlugin} }

func Words() engine.Words {
	return engine.Words{Tree: edge.Tree, Noun: edge.Noun, Titles: edge.Titles, ClockNoun: edge.ClockNoun, ClockNouns: edge.ClockNouns,
		EventNoun: edge.EventNoun, EventNouns: edge.EventNouns}
}
