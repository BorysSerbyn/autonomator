//go:build unix

package remote

import "os"

func AgentProblem() string {
	if os.Getenv("SSH_AUTH_SOCK") == "" {
		return "in the daemon, SSH_AUTH_SOCK isn't set, so ssh can't use your SSH agent's keys"
	}
	return ""
}
