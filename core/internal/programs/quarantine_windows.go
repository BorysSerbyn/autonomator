package programs

import (
	"errors"
	"io/fs"
	"os"
)

func unquarantine(path string) error {
	if err := os.Remove(path + ":Zone.Identifier"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
