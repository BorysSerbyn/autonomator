package names

import (
	"regexp"
	"strings"
)

var valid = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func Valid(name string) bool { return valid.MatchString(name) }

func OfAFolder(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, `/\:`)
}
