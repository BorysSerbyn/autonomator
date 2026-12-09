package winproc

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const DetachedFlags = windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW | windows.CREATE_BREAKAWAY_FROM_JOB

func Detach(cmd *exec.Cmd) {
	attr := cmd.SysProcAttr
	if attr == nil {
		attr = &syscall.SysProcAttr{}
	}
	attr.CreationFlags |= DetachedFlags
	if !canBreakAway() {
		attr.CreationFlags &^= windows.CREATE_BREAKAWAY_FROM_JOB
	}
	cmd.SysProcAttr = attr
}

func StartDetached(cmd *exec.Cmd) error {
	Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

var procIsProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

func canBreakAway() bool {
	var in int32
	if r, _, _ := procIsProcessInJob.Call(uintptr(windows.CurrentProcess()), 0, uintptr(unsafe.Pointer(&in))); r == 0 || in == 0 {
		return true
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return false
	}
	return info.BasicLimitInformation.LimitFlags&windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK != 0
}

type Process struct {
	PID  uint32
	Name string
}

func List() ([]Process, error) {
	var out []Process
	err := snapshot(func(e *windows.ProcessEntry32) {
		out = append(out, Process{PID: e.ProcessID, Name: windows.UTF16ToString(e.ExeFile[:])})
	})
	return out, err
}

func snapshot(each func(*windows.ProcessEntry32)) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		each(&e)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	return nil
}

func Created(pid uint32) (time.Time, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return time.Time{}, false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	return created(h)
}

func created(h windows.Handle) (time.Time, bool) {
	var c, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &c, &exited, &kernel, &user) != nil {
		return time.Time{}, false
	}
	return time.Unix(0, c.Nanoseconds()), true
}

func EndDescendants(root uint32, since, until time.Time) {
	parents := map[uint32]uint32{}
	if snapshot(func(e *windows.ProcessEntry32) { parents[e.ProcessID] = e.ParentProcessID }) != nil {
		return
	}
	spare := lineage(parents, windows.GetCurrentProcessId())
	kids := children(parents)
	seen := map[uint32]bool{root: true}
	type node struct {
		pid   uint32
		until time.Time
	}
	var queue []node
	for _, c := range kids[root] {
		queue = append(queue, node{c, until})
	}
	for ; len(queue) > 0; queue = queue[1:] {
		n := queue[0]
		if seen[n.pid] || spare[n.pid] {
			continue
		}
		seen[n.pid] = true
		if terminate(n.pid, since, n.until) {
			for _, c := range kids[n.pid] {
				queue = append(queue, node{c, time.Time{}})
			}
		}
	}
}

func terminate(pid uint32, since, until time.Time) bool {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if t, ok := created(h); ok && (!since.IsZero() && t.Before(since) || !until.IsZero() && !t.Before(until)) {
		return false
	}
	_ = windows.TerminateProcess(h, 1)
	return true
}

func EventExists(name string) bool {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	h, err := windows.OpenEvent(windows.SYNCHRONIZE, false, p)
	if err != nil {
		return !errors.Is(err, windows.ERROR_FILE_NOT_FOUND)
	}
	_ = windows.CloseHandle(h)
	return true
}

func Named(name string) bool {
	procs, err := List()
	if err != nil {
		return false
	}
	want := strings.ToLower(strings.TrimSuffix(strings.ToLower(name), ".exe"))
	for _, p := range procs {
		if strings.TrimSuffix(strings.ToLower(p.Name), ".exe") == want {
			return true
		}
	}
	return false
}

func ImagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer func() { _ = windows.CloseHandle(h) }()
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func Running(exe string) []uint32 {
	procs, err := List()
	if err != nil {
		return nil
	}
	base := strings.ToLower(exe[strings.LastIndexAny(exe, `\/`)+1:])
	var out []uint32
	for _, p := range procs {
		if strings.ToLower(p.Name) == base && strings.EqualFold(ImagePath(p.PID), exe) {
			out = append(out, p.PID)
		}
	}
	return out
}

func Terminate(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := windows.TerminateProcess(h, 1); err != nil {
		return err
	}
	_, _ = windows.WaitForSingleObject(h, 5000)
	return nil
}

func ShellOpen(target string, show int32) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, show)
}
