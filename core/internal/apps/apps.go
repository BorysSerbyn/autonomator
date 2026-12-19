package apps

import (
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
)

type Definition struct {
	installation.File
	Running     string
	Start, Stop string
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "apps") }
