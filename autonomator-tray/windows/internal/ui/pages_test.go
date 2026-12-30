package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func TestAPageIsInstalledAndUninstalledFromSettings(t *testing.T) {
	test.NewTempApp(t)
	win := test.NewTempWindow(t, nil)
	now := func(work func() func()) { work()() }
	o := newOptionalPages(cli.CLI{Path: "/nonexistent"}, win, now, now, func() {})
	asked := ""
	o.confirm = func(title, _, _ string, yes func()) { asked = title; yes() }
	o.list = []contract.OptionalPage{{Page: contract.Page{ID: "notes", Title: "Notes"}}}
	o.draw()
	o.install(o.list[0])
	if o.problems["notes"] == "" || len(o.doing) != 0 {
		t.Fatalf("a failed install shows %v, still doing %v", o.problems, o.doing)
	}
	o.uninstall(o.list[0])
	if !strings.Contains(asked, "Uninstall Notes?") {
		t.Fatalf("asked %q", asked)
	}
}
