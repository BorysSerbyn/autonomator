//go:build !unix && !windows

package engine

import "os/exec"

func startDetached(cmd *exec.Cmd, _ string) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
