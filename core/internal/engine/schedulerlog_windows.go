package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/loginitems"
)

var SchedulerLog = func(time.Time) (string, error) {
	cfg, err := config.DefaultPath()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(loginitems.SchedulerLog(filepath.Dir(cfg)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}
