package programs

import (
	"errors"
	"io/fs"
	"os"
)

// unquarantine removes the mark of the web (the Zone.Identifier stream)
// from the app's copy: adding the program was my approval, and a mark left
// on would make SmartScreen ask before scheduled runs.
func unquarantine(path string) error {
	if err := os.Remove(path + ":Zone.Identifier"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
