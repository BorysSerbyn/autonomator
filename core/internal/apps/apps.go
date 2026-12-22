package apps

import (
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Definition struct {
	installation.File
	Running     string
	Start, Stop string
	Checksums   map[string]string
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "apps") }

var Fields = []programs.Field{
	{Name: "running", Type: "path", Description: "Required. The script that says whether it's running: exit 0 when it is, 1 when it isn't; any other exit is an error, not an answer. Relative to this file's folder (or absolute); it's copied when the app is added."},
	{Name: "start", Type: "path", Description: "Required. The script that opens it, likewise."},
	{Name: "stop", Type: "path", Description: "Required. The script that quits it, likewise."},
	{Name: "description", Type: "string", Description: "What it is, in a line."},
	{Name: "name", Type: "string", Description: "Its name; when given, it must be the name it's added as."},
}
