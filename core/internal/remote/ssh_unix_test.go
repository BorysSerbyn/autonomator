//go:build unix

package remote

import "testing"

func TestAgentProblem(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	if AgentProblem() == "" {
		t.Error("no agent, no problem")
	}
	t.Setenv("SSH_AUTH_SOCK", "/tmp/agent.sock")
	if p := AgentProblem(); p != "" {
		t.Error(p)
	}
}
