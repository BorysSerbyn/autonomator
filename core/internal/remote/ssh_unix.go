//go:build unix

package remote

import (
	"os"
	"os/exec"
	"path/filepath"
)

func controlOptions(dir string) []string {
	if dir == "" {
		return nil
	}
	return []string{"-o", "ControlMaster=auto", "-o", "ControlPersist=60", "-o", "ControlPath=" + filepath.Join(dir, "%C")}
}

func noWindow(*exec.Cmd) {}

// AgentProblem is why ssh can't use the SSH agent from this process ("" when it can).
func AgentProblem() string {
	if os.Getenv("SSH_AUTH_SOCK") == "" {
		return "SSH_AUTH_SOCK isn't set for the scheduler, so ssh can't use your SSH agent's keys"
	}
	return ""
}
