package atomicfile

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// replaceFor is how long replace keeps trying while a reader has the file open.
const replaceFor = time.Second

// replace renames tmp over path. Windows refuses to while another process
// has path open (a reader: the scheduler, a frontend), so it's tried again
// for up to a second; readers open the app's files only briefly.
func replace(tmp, path string) error {
	deadline := time.Now().Add(replaceFor)
	for {
		err := os.Rename(tmp, path)
		if err == nil || !inUse(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// inUse is whether err says another process has the file open.
func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
