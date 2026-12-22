package apps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const (
	runningTimeout   = 10 * time.Second
	runningStopGrace = 100 * time.Millisecond
	runningFresh     = 5 * time.Second
)

var runningKept = 2 * time.Minute

var answers = struct {
	sync.Mutex
	last map[string]runningCheck
}{last: map[string]runningCheck{}}

func lastAnswer(d Definition, running bool, err error, now time.Time) (bool, error) {
	key := d.Name() + "\x00" + d.Running
	answers.Lock()
	defer answers.Unlock()
	if err == nil {
		answers.last[key] = runningCheck{running, nil, now}
	} else if last, ok := answers.last[key]; ok && now.Sub(last.at) < runningKept {
		return last.running, nil
	}
	return running, err
}

type RunningChecks struct {
	mu   sync.Mutex
	seen map[string]runningCheck
}

type runningCheck struct {
	running bool
	err     error
	at      time.Time
}

func (c *RunningChecks) Recent(d Definition) (bool, error) {
	c.mu.Lock()
	seen, ok := c.seen[d.Name()]
	c.mu.Unlock()
	if ok && time.Since(seen.at) < runningFresh {
		return seen.running, seen.err
	}
	return c.Check(context.Background(), d)
}

func (c *RunningChecks) Check(ctx context.Context, d Definition) (bool, error) {
	sctx, cancel := context.WithTimeout(ctx, runningTimeout)
	defer cancel()
	res, err := d.exec(sctx, d.Running, runningStopGrace)
	running := err == nil
	switch {
	case running:
	case sctx.Err() == nil && res != nil && res.ExitCode == 1:
		err = nil
	case sctx.Err() == nil && res != nil && res.ExitCode > 1:
		err = fmt.Errorf("its running script answered neither 0 (running) nor 1 (not running): %w", err)
	default:
		err = fmt.Errorf("its running script didn't answer: %w", err)
	}
	now := time.Now()
	running, err = lastAnswer(d, running, err, now)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = map[string]runningCheck{}
	}
	c.seen[d.Name()] = runningCheck{running, err, now}
	return running, err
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
