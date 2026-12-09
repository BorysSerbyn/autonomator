//go:build !windows

package claudecode

// claudeInstalls: claude's installers put it on the login shell's PATH here.
func claudeInstalls() []string { return nil }
