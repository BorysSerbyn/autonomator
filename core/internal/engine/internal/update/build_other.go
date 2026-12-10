//go:build !darwin && !linux

package update

import "errors"

func buildSteps(string, []string) ([][]string, error) {
	return nil, errors.New("building from source isn't supported on this OS")
}
