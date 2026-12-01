//go:build !windows

package programs

import "io/fs"

// systemEnv: nothing beyond Environment's own is needed here.
var systemEnv []string

// IsExecutable is whether a file can be run as a program: one with an
// execute bit.
func IsExecutable(_ string, info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// notExecutable says how to make a file one IsExecutable runs.
func notExecutable(exe string) string { return "its executable " + exe + " can't be run (chmod +x it)" }

// command is what runs exe with args: exe itself.
func command(exe string, args []string) (string, []string) { return exe, args }
