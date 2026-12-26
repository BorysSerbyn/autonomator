package remote

import (
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func Split(name string) (remoteName, local string) {
	if r, n, ok := strings.Cut(name, ":"); ok {
		return r, n
	}
	return "", name
}

func Join(remoteName, name string) string { return runstatus.Qualified(remoteName, name) }
