//go:build unix

package remote

import "os"

func hasAgent() bool { return os.Getenv("SSH_AUTH_SOCK") != "" }
