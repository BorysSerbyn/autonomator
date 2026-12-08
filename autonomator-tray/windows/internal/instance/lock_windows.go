package instance

import (
	"errors"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// lockOffset: the lock is on one byte far past the end of the file, so it
// never stops another process reading the holder's PID in it (Windows' locks
// are mandatory for the bytes they cover).
const lockOffset = math.MaxUint32

// tryLock takes the lock on f if no one holds it.
func tryLock(f *os.File) (bool, error) {
	ol := &windows.Overlapped{Offset: lockOffset, OffsetHigh: lockOffset}
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}

// terminate ends the process pid: Windows has no signal to ask a GUI
// program with, and the window has nothing to save.
func terminate(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	return windows.TerminateProcess(h, 1)
}

// userDir is my own folder for an app's windows' locks and sockets, where
// there's no runtime folder: %LOCALAPPDATA%\<app>.
func userDir(app string) string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, app)
}
