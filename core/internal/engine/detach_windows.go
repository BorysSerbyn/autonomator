package engine

import (
	"os/exec"

	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

// startDetached starts cmd so it outlives this process and whatever stops
// it (the scheduler, which an update restarts), with no window.
func startDetached(cmd *exec.Cmd, _ string) error { return winproc.StartDetached(cmd) }
