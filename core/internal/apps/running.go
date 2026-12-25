package apps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const (
	runningTimeout   = 10 * time.Second
	runningStopGrace = 100 * time.Millisecond
)

func (d Definition) IsRunning(ctx context.Context) (bool, error) {
	sctx, cancel := context.WithTimeout(ctx, runningTimeout)
	defer cancel()
	res, err := d.exec(sctx, d.Running, runningStopGrace)
	switch {
	case err == nil:
		return true, nil
	case sctx.Err() == nil && res != nil && res.ExitCode == 1:
		return false, nil
	case sctx.Err() == nil && res != nil && res.ExitCode > 1:
		return false, fmt.Errorf("its running script answered neither 0 (running) nor 1 (not running): %w", err)
	}
	return false, fmt.Errorf("its running script didn't answer: %w", err)
}

func (d Definition) RunScript(ctx context.Context, script string, timeout time.Duration) error {
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := d.exec(sctx, script, 0)
	return err
}

func (d Definition) exec(ctx context.Context, script string, grace time.Duration) (*programs.Execution, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return programs.Exec(ctx, programs.Invocation{Executable: script, Checksum: d.Checksums[script], Dir: filepath.Dir(d.Path()), Env: programs.Environment(home, "", nil), StopGrace: grace})
}
