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

func KeepAwake() (release func()) {
	done, held := make(chan struct{}), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		_, _, _ = procSetThreadExecutionState.Call(esContinuous | esSystemRequired)
		close(held)
		<-done
		_, _, _ = procSetThreadExecutionState.Call(esContinuous)
	}()
	<-held
	var once sync.Once
	return func() { once.Do(func() { close(done) }) }
}

func FullyAwake() bool { return true }
