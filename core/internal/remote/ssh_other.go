//go:build !unix

package remote

func controlOptions(string) []string { return nil }

// AgentProblem is why ssh started by this process (the scheduler) can't use the SSH agent ("" when it can).
func AgentProblem() string { return "" }
