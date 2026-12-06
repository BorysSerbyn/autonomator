package remote

import "strings"

// Split is a name's remote and its name there: "homelab:standup" is homelab's standup; an unqualified name has no remote.
func Split(name string) (remoteName, local string) {
	if r, n, ok := strings.Cut(name, ":"); ok {
		return r, n
	}
	return "", name
}

// Join qualifies a name with its remote: "homelab", "standup" is "homelab:standup"; an empty name stays empty.
func Join(remoteName, name string) string {
	if name == "" {
		return ""
	}
	return remoteName + ":" + name
}
