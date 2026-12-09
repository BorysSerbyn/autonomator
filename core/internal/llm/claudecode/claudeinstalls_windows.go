package claudecode

import (
	"os"
	"path/filepath"
)

// claudeInstalls are where Claude Code's native installer puts claude on
// Windows, which doesn't always add it to PATH.
func claudeInstalls() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, ".local", "bin", "claude.exe")}
}
