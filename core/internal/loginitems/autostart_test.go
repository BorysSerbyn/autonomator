package loginitems

import "testing"

const entry = "[Desktop Entry]\nType=Application\nName=Acme Autonomator\nExec=/opt/acme/bin/autonomator-tray\n"

func TestAutostart(t *testing.T) {
	if !autostartEnabled(entry) {
		t.Fatal("a plain entry doesn't start at login")
	}
	off := setAutostart(entry, false)
	if off != entry+"Hidden=true\n" || autostartEnabled(off) {
		t.Fatalf("off: %q", off)
	}
	if on := setAutostart(off, true); on != entry || !autostartEnabled(on) {
		t.Fatalf("on: %q", on)
	}
}
