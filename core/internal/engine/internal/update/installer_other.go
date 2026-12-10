//go:build !windows

package update

import (
	"context"
	"os/exec"
)

const InstallerName = "install-app.sh"

func InstallerCommand(ctx context.Context, script string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "bash", append([]string{script}, args...)...)
}
