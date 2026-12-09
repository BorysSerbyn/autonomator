package programs

import (
	"errors"

	"golang.org/x/sys/unix"
)

const quarantineAttr = "com.apple.quarantine"

func unquarantine(path string) error {
	if err := unix.Removexattr(path, quarantineAttr); err != nil && !errors.Is(err, unix.ENOATTR) {
		return err
	}
	return nil
}
