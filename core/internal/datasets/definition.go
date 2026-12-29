package datasets

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type Definition struct {
	installation.File
	Version  int
	Kinds    []Kind
	Migrate  string
	Checksum string
}

type Kind struct {
	Name   string
	Path   string
	Schema string
	Keep   time.Duration
}

const forever = "forever"

func (k Kind) KeptFor() string {
	if k.Keep == 0 {
		return forever
	}
	return settings.DurationText(k.Keep)
}

func (d Definition) SameRules(as Definition) bool {
	return d.Version == as.Version && slices.EqualFunc(d.Kinds, as.Kinds, func(a, b Kind) bool { return a.Path == b.Path && a.Schema == b.Schema })
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "datasets") }

var Fields = []programs.Field{
	{Name: "version", Type: "number", Description: "Required. Which version of the dataset this file describes: 1 to begin with, and the next one when what's already written wouldn't fit any more."},
	{Name: "files", Type: "map of kind: file", Description: "Required. Each kind of file it keeps, by a name of its own, with its path, schema and keep. Nothing else can be written to it."},
	{Name: "files.<kind>.path", Type: "text", Description: "Required. Where files of this kind go, such as captures/*/*.json: * is anything but a /, and it ends in .json. No file may belong to two kinds."},
	{Name: "files.<kind>.schema", Type: "JSON Schema", Description: "Required. What fits: a JSON Schema (2020-12 or draft-07), written here as YAML. A file that doesn't fit is refused."},
	{Name: "files.<kind>.keep", Type: "text", Description: "Required. How long a file is kept from when it was last written, such as 14d or 36h, and at least 1h; or forever. The dataset deletes it once that's over."},
	{Name: "migrate", Type: "path", Description: "The script that converts the files of an earlier version to this one, relative to this file's folder (or absolute). It's copied when the dataset is added, and only a version after the first can have one."},
	{Name: "description", Type: "text", Description: "What it holds, in a line."},
	{Name: "name", Type: "text", Description: "Its name; when given, it must be the name it's added as."},
}
