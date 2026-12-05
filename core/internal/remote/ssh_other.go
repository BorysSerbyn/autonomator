//go:build !unix

package remote

func controlOptions(string) []string { return nil }

// AgentProblem is why ssh can't use the SSH agent from this process ("" when it can).
func AgentProblem() string { return "" }
