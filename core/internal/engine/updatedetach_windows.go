package engine

import (
	"os/exec"

	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

func startDetached(cmd *exec.Cmd, _ string) error { return winproc.StartDetached(cmd) }
