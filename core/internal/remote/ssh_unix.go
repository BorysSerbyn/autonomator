//go:build unix

package remote

import (
	"os"
	"path/filepath"
)

const socketPathMax = 104

func controlOptions(dir string) []string {
	path := filepath.Join(dir, "%C")
	if dir == "" || len(path)-2+40+17 >= socketPathMax || os.MkdirAll(dir, 0o700) != nil {
		return nil
	}
	return []string{"-o", "ControlMaster=auto", "-o", "ControlPersist=60", "-o", "ControlPath=" + path}
}

// AgentProblem is why ssh started by this process (the scheduler) can't use the SSH agent ("" when it can).
func AgentProblem() string {
	if os.Getenv("SSH_AUTH_SOCK") == "" {
		return "the scheduler has no SSH_AUTH_SOCK, so its ssh can't use your SSH agent's keys"
	}
	return ""
}
