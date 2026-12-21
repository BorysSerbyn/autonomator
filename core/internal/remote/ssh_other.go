//go:build !unix

package remote

func hasAgent() bool { return true }
