package engine

import (
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/loginitems"
)

func daemonLogFile() (string, error) {
	cfg, err := config.DefaultPath()
	if err != nil {
		return "", err
	}
	return loginitems.DaemonLog(filepath.Dir(cfg)), nil
}

func systemLog(time.Time) (string, error) { return "", nil }
