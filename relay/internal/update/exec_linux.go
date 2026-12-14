package update

import (
	"os"
	"strconv"
	"syscall"
)

func execPath(f *os.File) (string, error) {
	raw, err := f.SyscallConn()
	if err != nil {
		return "", err
	}
	path := ""
	var cleared error
	if err := raw.Control(func(fd uintptr) {
		if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_SETFD, 0); errno != 0 {
			cleared = errno
		}
		path = "/proc/self/fd/" + strconv.FormatUint(uint64(fd), 10)
	}); err != nil {
		return "", err
	}
	if cleared != nil {
		return "", cleared
	}
	if _, err := os.Stat(path); err != nil {
		return f.Name(), nil
	}
	return path, nil
}
