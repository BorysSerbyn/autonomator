package apps

import (
	"path/filepath"
)

type ExternalApp struct {
	Name        string
	Dir, Path   string
	Description string
	Running     string
	Start, Stop string
	Source      string
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "apps") }
