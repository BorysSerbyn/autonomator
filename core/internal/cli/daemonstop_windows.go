package cli

import (
	"context"
	"errors"
	"os"
	"strconv"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/process-automator/core/internal/engine"
	"github.com/BorysSerbyn/process-automator/core/internal/filelock"
	"github.com/BorysSerbyn/process-automator/core/internal/loginitems"
)

// daemonContext ends ctx when the daemon is asked to stop: on Windows,
// which can't signal a process that shares no console, by its named stop
// event (`login-items stop` sets it). Its PID is written, for ending one
// that doesn't stop. Another daemon already running is left alone (this one
// won't get its lock). done cleans up.
func daemonContext(ctx context.Context, a *engine.App) (_ context.Context, done func()) {
	if unlock, err := filelock.Lock(a.Layout.DaemonLock(), false); errors.Is(err, filelock.ErrHeld) {
		return ctx, func() {}
	} else if err == nil {
		unlock()
	}
	name, err := windows.UTF16PtrFromString(loginitems.StopEventName(a.Layout.DaemonLock()))
	if err != nil {
		return ctx, func() {}
	}
	ev, err := windows.CreateEvent(nil, 1, 0, name)
	if ev == 0 {
		return ctx, func() {}
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.ResetEvent(ev) // set for a daemon that's gone
	}
	pidFile := loginitems.SchedulerPIDFile(a.Layout.Data())
	_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o600)
	ctx, stopWatching := onEvent(ctx, ev)
	return ctx, func() {
		stopWatching()
		_ = os.Remove(pidFile)
		_ = windows.CloseHandle(ev)
	}
}

// onEvent is ctx ended when ev is set. stop ends it too, and returns once
// nothing waits on ev any more, so ev can then be closed (closing a handle
// while a wait on it is pending is undefined).
func onEvent(ctx context.Context, ev windows.Handle) (_ context.Context, stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	waited := make(chan struct{})
	go func() {
		defer close(waited)
		for ctx.Err() == nil {
			if r, err := windows.WaitForSingleObject(ev, 200); err == nil && r == windows.WAIT_OBJECT_0 {
				cancel()
			}
		}
	}()
	return ctx, func() {
		cancel()
		<-waited
	}
}
