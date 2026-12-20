package store

import (
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

var StreamFields = append([]programs.Field{
	{Name: "mode", Type: "poll or live", Description: "Required. poll: run every interval, printing what's new since its cursor, then exit (a discrete stream: an event shows up to an interval late). live: run once and keep printing events as they happen; started again when it ends."},
	{Name: "events", Type: "map", Description: "The events it prints: each type with its label, what it means in words (key.end: End key pressed). A " + edge.EventNoun + " listening to it picks its on.type from them, and its windows say the label; an event of another type is dropped. Left out, it may print any type."},
	{Name: "interval", Type: "duration", Description: "poll only: how often it's run (default 1m, at least 5s)."},
	{Name: "timeout", Type: "duration", Description: "poll only: how long one poll may take before it's stopped (default 30s)."},
}, programs.FieldsWithout("writes", "holds")...)

func StreamsIn(store string) programs.Folder[streams.Definition] {
	return programs.Folder[streams.Definition]{Dir: store, Noun: "stream", Create: "add", Read: loadStream,
		File: streamFile,
		Check: func(name, from string, raw []byte) (string, []string, error) {
			parsed, err := streams.Parse(name, from, string(raw))
			return streams.File, []string{programs.Beside(from, parsed.Executable)}, err
		}}
}

func streamFile(dir string) string { return filepath.Join(dir, streams.File) }

func loadStream(dir string) (streams.Definition, error) {
	name := filepath.Base(dir)
	file := streamFile(dir)
	raw, err := os.ReadFile(file)
	if err != nil {
		return streams.Definition{}, err
	}
	parsed, err := streams.Parse(name, file, string(raw))
	if err != nil {
		return streams.Definition{}, err
	}
	parsed.Program, err = programs.Locate(parsed.Program, dir)
	return parsed, err
}
