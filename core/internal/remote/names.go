package remote

import "strings"

func Split(name string) (remoteName, local string) {
	if r, n, ok := strings.Cut(name, ":"); ok {
		return r, n
	}
	return "", name
}
