package cli

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestOnEvent(t *testing.T) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(ev) }()

	ctx, stop := onEvent(context.Background(), ev)
	if err := windows.SetEvent(ev); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("setting the event didn't end the context")
	}
	stop()

	_ = windows.ResetEvent(ev)
	ctx, stop = onEvent(context.Background(), ev)
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stop didn't return")
	}
	if ctx.Err() == nil {
		t.Error("stop left the context running")
	}
}
