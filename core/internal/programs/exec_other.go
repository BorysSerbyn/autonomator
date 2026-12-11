//go:build !windows

package programs

import (
	"io/fs"
	"os"
	"os/exec"
)

var systemEnv []string

func IsExecutable(_ string, info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func notExecutable(exe string) string { return "its executable " + exe + " can't be run (chmod +x it)" }

func command(exe string, args []string) (string, []string) { return exe, args }

func inherit(cmd *exec.Cmd, files []*os.File) error {
	cmd.ExtraFiles = files
	return nil
}
