//go:build !windows

package update

import "strings"

func buildCommand(dir string, installerArgs []string) ([]string, error) {
	return []string{"make", "install", "SOURCE_DIR=" + dir, "INSTALL_ARGS=" + strings.Join(installerArgs, " ")}, nil
}
