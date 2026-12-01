package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/process-automator/core/internal/config"
	"github.com/BorysSerbyn/process-automator/core/internal/loginitems"
)

// schedulerLog is the scheduler's log since a time: on Windows, the file
// `login-items start` has it write, all of it; the caller keeps the lines
// it needs. None yet is empty. Tests replace it.
var schedulerLog = func(time.Time) (string, error) {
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
