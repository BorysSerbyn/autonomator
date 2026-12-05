//go:build unix

package remote

import "os"

// AgentProblem is why ssh started by this process can't use the SSH agent ("" when it can).
func AgentProblem() string {
	if os.Getenv("SSH_AUTH_SOCK") == "" {
		return "SSH_AUTH_SOCK isn't set, so ssh can't use your SSH agent's keys"
	}
	return ""
}
