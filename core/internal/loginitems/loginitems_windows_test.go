package loginitems

import (
	"strings"
	"testing"
)

// fakeRun stands in for the Run key: tests never touch the registry.
type fakeRun struct{ installedNames, off map[string]bool }

func (f *fakeRun) installed(name string) bool { return f.installedNames[name] }
func (f *fakeRun) approved(name string) bool  { return !f.off[name] }
func (f *fakeRun) setApproved(name string, on bool) error {
	f.off[name] = !on
	return nil
}

func TestWindowsLoginItems(t *testing.T) {
	labels := Labels()
	f := &fakeRun{installedNames: map[string]bool{labels["scheduler"]: true}, off: map[string]bool{}}
	old := runEntries
	runEntries = f
	t.Cleanup(func() { runEntries = old })

	items, err := List(labels)
	if err != nil {
		t.Fatal(err)
	}
	st := Summarize(items)
	if !st.Installed || !st.Enabled {
		t.Fatalf("installed scheduler, no tray: %+v", st)
	}
	if err := Set(labels, false); err != nil {
		t.Fatal(err)
	}
	if !f.off[labels["scheduler"]] || f.off[labels["ui"]] {
		t.Errorf("only what's installed is turned off: %v", f.off)
	}
	items, _ = List(labels)
	if Summarize(items).Enabled {
		t.Error("still enabled after disabling")
	}
	if err := Set(labels, true); err != nil {
		t.Fatal(err)
	}
	items, _ = List(labels)
	if !Summarize(items).Enabled {
		t.Error("not enabled again")
	}
}

func TestStopEventName(t *testing.T) {
	a, b := StopEventName(`C:\Users\me\AppData\Roaming\x\daemon.lock`), StopEventName(`c:\users\me\appdata\roaming\x\daemon.lock`)
	if a != b || !strings.HasPrefix(a, `Local\`) {
		t.Errorf("%q, %q", a, b)
	}
	if a == StopEventName(`D:\data\daemon.lock`) {
		t.Error("another data folder has the same event")
	}
}
