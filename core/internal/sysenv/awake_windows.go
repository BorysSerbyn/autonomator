package sysenv

import (
	"runtime"
	"sync"

	"golang.org/x/sys/windows"
)

var procSetThreadExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

const (
	esContinuous     = 0x80000000
	esSystemRequired = 0x00000001
)

// KeepAwake holds off the computer sleeping on its own until release is
// called, so a run isn't cut off halfway. Windows keeps the request per
// thread, so it's held by a thread of its own, which ends (dropping it) on
// release, or with the process.
func KeepAwake() (release func()) {
	done, held := make(chan struct{}), make(chan struct{})
	go func() {
		runtime.LockOSThread() // never unlocked: the thread ends with the request
		_, _, _ = procSetThreadExecutionState.Call(esContinuous | esSystemRequired)
		close(held)
		<-done
		_, _, _ = procSetThreadExecutionState.Call(esContinuous)
	}()
	<-held
	var once sync.Once
	return func() { once.Do(func() { close(done) }) }
}

// FullyAwake is whether the computer is awake for work. On Windows it always
// is when this runs: it has no dark wakes that run apps (Modern Standby's
// connected standby doesn't run desktop apps).
func FullyAwake() bool { return true }
