package engine

import "strings"

func processCheck(process string) (script, body string) {
	return "running.ps1", "if (Get-Process -Name '" + strings.ReplaceAll(process, "'", "''") + "' -ErrorAction SilentlyContinue) { exit 0 }\nexit 1\n"
}
