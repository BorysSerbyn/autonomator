package datasets

import (
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Definition struct {
	installation.File
	Version int
	Kinds   []Kind
}

type Kind struct {
	Name   string
	Path   string
	Schema string
	Keep   string
}

const Forever = "forever"

func Dir(dataDir string) string { return filepath.Join(dataDir, "datasets") }

var Fields = []programs.Field{
	{Name: "version", Type: "number", Description: "Required. Which version of the dataset this file describes: 1 to begin with, and the next one when what's already written wouldn't fit any more."},
	{Name: "files", Type: "map of kind: file", Description: "Required. Each kind of file it keeps, by a name of its own, with its path, schema and keep. Nothing else can be written to it."},
	{Name: "files.<kind>.path", Type: "text", Description: "Required. Where files of this kind go, such as captures/*/*.json: * is anything but a /, and it ends in .json. No file may belong to two kinds."},
	{Name: "files.<kind>.schema", Type: "JSON Schema", Description: "Required. What fits: a JSON Schema (2020-12 or draft-07), written here as YAML. A file that doesn't fit is refused."},
	{Name: "files.<kind>.keep", Type: "text", Description: "Required. How long a file is kept: forever."},
	{Name: "description", Type: "text", Description: "What it holds, in a line."},
	{Name: "name", Type: "text", Description: "Its name; when given, it must be the name it's added as."},
}
