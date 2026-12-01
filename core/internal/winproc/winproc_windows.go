package winproc

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DetachedFlags start a process that outlives the one starting it and the
// console it ran in: a process group of its own (so a Ctrl+C there doesn't
// reach it, and it can be sent Ctrl+Break alone), out of the starter's job
// (a terminal's or a frontend's, which may end everything in it), with a
// console of its own that's never shown, which what it starts shares.
const DetachedFlags = windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW | windows.CREATE_BREAKAWAY_FROM_JOB

// Detach has cmd start with DetachedFlags. In a job that doesn't allow
// breaking away, it starts in that job.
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

// StartDetached starts cmd detached (Detach) and lets it go.
func StartDetached(cmd *exec.Cmd) error {
	Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

var procIsProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

// canBreakAway is whether a process this one starts may leave its job: it's
// in none, or in one that allows it (starting one with
// CREATE_BREAKAWAY_FROM_JOB otherwise fails).
func canBreakAway() bool {
	var in int32
	if r, _, _ := procIsProcessInJob.Call(uintptr(windows.CurrentProcess()), 0, uintptr(unsafe.Pointer(&in))); r == 0 || in == 0 {
		return true
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	// No handle: the job this process is in.
	if err := windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return false
	}
	return info.BasicLimitInformation.LimitFlags&windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK != 0
}

// Process is one running process.
type Process struct {
	PID uint32
	// Name is its executable's file name (procauto.exe).
	Name string
}

// List is the processes running now.
func List() ([]Process, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []Process
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out = append(out, Process{PID: e.ProcessID, Name: windows.UTF16ToString(e.ExeFile[:])})
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return out, err
	}
	return out, nil
}

// Named is whether a process runs whose executable is name (with or
// without .exe, in any case).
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

// ImagePath is the full path of the executable process pid runs, or "".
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

// Running are the processes whose executable is exe (a full path, compared
// in any case).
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

// Terminate ends process pid at once.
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

// ShellOpen asks the shell to open target (a file, folder, app or URL) as a
// double-click would, its window shown as show says (windows.SW_*).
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
