package sysenv

import (
	"context"
	"syscall"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/godbus/dbus/v5"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func KeepAwake() (release func()) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return func() {}
	}
	defer func() { _ = conn.Close() }()
	for _, what := range []string{"sleep:idle", "idle"} {
		if fd, err := inhibit(conn, what); err == nil {
			return func() { _ = syscall.Close(int(fd)) }
		}
	}
	return func() {}
}

func inhibit(conn *dbus.Conn, what string) (dbus.UnixFD, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var fd dbus.UnixFD
	err := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1").
		CallWithContext(ctx, "org.freedesktop.login1.Manager.Inhibit", 0,
			what, product.Name, "running a "+vocabulary.ClockNoun, "block").Store(&fd)
	return fd, err
}

func FullyAwake() bool { return true }
