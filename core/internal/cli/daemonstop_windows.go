package cli

import (
	"context"
	"errors"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/loginitems"
)

func daemonContext(ctx context.Context, a *engine.App) (_ context.Context, done func()) {
	name, err := windows.UTF16PtrFromString(loginitems.StopEventName(a.Layout.DaemonLock()))
	if err != nil {
		return ctx, func() {}
	}
	ev, err := windows.CreateEvent(nil, 1, 0, name)
	if ev == 0 {
		return ctx, func() {}
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.CloseHandle(ev)
		return ctx, func() {}
	}
	pidFile := loginitems.SchedulerPIDFile(a.Layout.Data())
	_ = loginitems.WritePID(pidFile)
	ctx, stopWatching := onEvent(ctx, ev)
	return ctx, func() {
		stopWatching()
		loginitems.RemovePID(pidFile)
		_ = windows.CloseHandle(ev)
	}
}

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
