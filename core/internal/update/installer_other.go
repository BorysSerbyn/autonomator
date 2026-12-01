//go:build !windows

package update

import (
	"context"
	"os/exec"
)

// InstallerName is the installer script inside an artifact, next to its
// templates (macOS: Contents/Resources; Linux: share/<Folder>).
const InstallerName = "install-app.sh"

// InstallerCommand runs an installer script with args, through bash.
func InstallerCommand(ctx context.Context, script string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "bash", append([]string{script}, args...)...)
}
