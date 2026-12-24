package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

type usage struct {
	cpuSeconds   float64
	writtenBytes int64
	rssBytes     int64
	shown        shown
}

func readUsage(pid int) (usage, error) {
	cpu, err := cpuSeconds(pid)
	if err != nil {
		return usage{}, err
	}
	written, err := procField(pid, "io", "wchar:")
	if err != nil {
		return usage{}, err
	}
	rss, err := procField(pid, "status", "VmRSS:")
	if err != nil {
		return usage{}, err
	}
	return usage{cpuSeconds: cpu, writtenBytes: written, rssBytes: rss * 1024}, nil
}

func cpuSeconds(pid int) (float64, error) {
	const wholeProcess = 2
	clock := ^pid<<3 | wholeProcess
	var used syscall.Timespec
	if _, _, errno := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, uintptr(clock), uintptr(unsafe.Pointer(&used)), 0); errno != 0 {
		return 0, fmt.Errorf("the CPU clock of process %d: %w", pid, errno)
	}
	return float64(used.Nano()) / 1e9, nil
}

func procField(pid int, file, key string) (int64, error) {
	path := fmt.Sprintf("/proc/%d/%s", pid, file)
	contents, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(contents)) {
		if rest, found := strings.CutPrefix(line, key); found {
			return strconv.ParseInt(strings.Fields(rest)[0], 10, 64)
		}
	}
	return 0, fmt.Errorf("%s has no %s", path, key)
}

func bytesKept(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}
