//go:build !windows

package stillness

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

const portalWait = 200 * time.Millisecond

func Preferred() bool {
	bus, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	ctx, done := context.WithTimeout(context.Background(), portalWait)
	defer done()
	read := func(namespace, key string) any {
		var value dbus.Variant
		_ = bus.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop").
			CallWithContext(ctx, "org.freedesktop.portal.Settings.ReadOne", 0, namespace, key).Store(&value)
		return value.Value()
	}
	return read("org.freedesktop.appearance", "reduced-motion") == uint32(1) || read("org.gnome.desktop.interface", "enable-animations") == false
}
