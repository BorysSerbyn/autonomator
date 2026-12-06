//go:build !unix

package remote

// AgentProblem is why ssh started by this process can't use the SSH agent ("" when it can).
func AgentProblem() string { return "" }
