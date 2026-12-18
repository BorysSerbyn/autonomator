package engine

import (
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func daemonLogFile() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Logs", product.Folder, "daemon.log"), nil
}

func systemLog(time.Time) (string, error) { return "", nil }
