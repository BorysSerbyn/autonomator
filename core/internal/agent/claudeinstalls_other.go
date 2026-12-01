//go:build !windows

package agent

// claudeInstalls: claude's installers put it on the login shell's PATH here.
func claudeInstalls() []string { return nil }
