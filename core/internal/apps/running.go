package apps

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const (
	runningTimeout = 10 * time.Second
	runningFresh   = 5 * time.Second
)

type RunningChecks struct {
	mu   sync.Mutex
	seen map[string]runningCheck
}

type runningCheck struct {
	running bool
	at      time.Time
}

func (c *RunningChecks) Recent(d ExternalApp) bool {
	c.mu.Lock()
	seen, ok := c.seen[d.Name]
	c.mu.Unlock()
	if ok && time.Since(seen.at) < runningFresh {
		return seen.running
	}
	return c.Check(context.Background(), d)
}

func (c *RunningChecks) Check(ctx context.Context, d ExternalApp) bool {
	running := d.RunScript(ctx, d.Running, runningTimeout) == nil
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = map[string]runningCheck{}
	}
	c.seen[d.Name] = runningCheck{running, time.Now()}
	return running
}

func (d ExternalApp) RunScript(ctx context.Context, script string, timeout time.Duration) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err = programs.Exec(sctx, programs.Invocation{Executable: script, Dir: d.Dir, Env: programs.Environment(home, nil)})
	return err
}
