package names

import "regexp"

var valid = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func Valid(name string) bool { return valid.MatchString(name) }
