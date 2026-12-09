package loginitems

import "strings"

func autostartEnabled(entry string) bool {
	for _, line := range strings.Split(entry, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch strings.TrimSpace(key) {
		case "Hidden":
			if strings.TrimSpace(value) == "true" {
				return false
			}
		case "X-GNOME-Autostart-enabled":
			if strings.TrimSpace(value) == "false" {
				return false
			}
		}
	}
	return true
}

func setAutostart(entry string, on bool) string {
	var out []string
	for _, line := range strings.Split(strings.TrimRight(entry, "\n"), "\n") {
		key, _, _ := strings.Cut(strings.TrimSpace(line), "=")
		if k := strings.TrimSpace(key); k == "Hidden" || k == "X-GNOME-Autostart-enabled" {
			continue
		}
		out = append(out, line)
	}
	if !on {
		out = append(out, "Hidden=true")
	}
	return strings.Join(out, "\n") + "\n"
}
