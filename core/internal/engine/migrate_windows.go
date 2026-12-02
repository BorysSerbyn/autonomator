package engine

import (
	"fmt"
	"os/exec"
	"strings"
)

// linkFolder leaves a link at former to the folder moved to own: a
// junction, which needs no privilege (a symbolic link does).
func linkFolder(own, former string) error {
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", former, own).CombinedOutput(); err != nil {
		return fmt.Errorf("mklink /J: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
