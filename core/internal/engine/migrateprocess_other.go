//go:build !windows

package engine

import "strings"

func processCheck(process string) (script, body string) {
	return "running", "#!/bin/sh\nexec pgrep -x '" + strings.ReplaceAll(process, "'", `'\''`) + "' >/dev/null\n"
}
