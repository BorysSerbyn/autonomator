package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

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
	texts := func(p contract.OptionalPage) (texts []string) {
		for _, b := range o.buttons(p) {
			texts = append(texts, b.(*widget.Button).Text)
		}
		return texts
	}
	notes := contract.Page{ID: "notes", Title: "Notes"}
	for want, p := range map[string]contract.OptionalPage{
		"Install":                        {Page: notes, CanInstall: true},
		"Uninstall…":                     {Page: notes, Installed: true},
		"Add what's missing, Uninstall…": {Page: notes, Installed: true, CanInstall: true},
	} {
		if got := strings.Join(texts(p), ", "); got != want {
			t.Errorf("offers %s, not %s", got, want)
		}
	}
	o.list = []contract.OptionalPage{{Page: notes, CanInstall: true}}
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
