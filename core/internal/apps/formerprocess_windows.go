package apps

import "strings"

func processCheck(process string) (script, body string) {
	name := process
	if strings.HasSuffix(strings.ToLower(name), ".exe") {
		name = name[:len(name)-len(".exe")]
	}
	return "running.ps1", "if (Get-Process -Name '" + strings.ReplaceAll(name, "'", "''") + "' -ErrorAction SilentlyContinue) { exit 0 }\nexit 1\n"
}
