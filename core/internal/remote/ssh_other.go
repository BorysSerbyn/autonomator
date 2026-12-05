//go:build !unix && !windows

package remote

import "os/exec"

func controlOptions(string) []string { return nil }

func noWindow(*exec.Cmd) {}

// AgentProblem is why ssh can't use the SSH agent from this process ("" when it can).
func AgentProblem() string { return "" }
