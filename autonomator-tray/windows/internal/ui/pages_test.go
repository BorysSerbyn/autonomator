package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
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
	o.confirm = func(title, message, _ string, yes func()) { asked = title + " " + message; yes() }
	texts := func(p contract.OptionalPage) (texts []string) {
		for _, b := range o.buttons(p) {
			texts = append(texts, b.(*widget.Button).Text)
		}
		return texts
	}
	notes := contract.Page{ID: "notes", Title: "Notes"}
	offers := func(label string) []contract.Action {
		return []contract.Action{{Name: "review", Command: []string{"pages", "review", "notes"}},
			{Name: "install", Label: label, Review: true, Command: []string{"pages", "install", "notes", "--yes"}}}
	}
	uninstalls := contract.Action{Name: "uninstall", Label: "Uninstall…", Command: []string{"pages", "uninstall", "notes", "--copies", "weekly"},
		Confirm: &contract.Confirm{Title: "Uninstall Notes?", Text: "The automation weekly goes too."}}
	for want, p := range map[string]contract.OptionalPage{
		"Install…":                        {Page: notes, CanInstall: true, Actions: offers("Install…")},
		"Uninstall…":                      {Page: notes, Installed: true, Actions: []contract.Action{uninstalls}},
		"Add what's missing…, Uninstall…": {Page: notes, Installed: true, CanInstall: true, Actions: append(offers("Add what's missing…"), uninstalls)},
	} {
		if got := strings.Join(texts(p), ", "); got != want {
			t.Errorf("offers %s, not %s", got, want)
		}
	}
	o.uninstall(contract.OptionalPage{Page: notes}, uninstalls)
	if asked != "Uninstall Notes? The automation weekly goes too." || o.problems["notes"] == "" || len(o.doing) != 0 {
		t.Fatalf("asked %q; a failure shows %v, still doing %v", asked, o.problems, o.doing)
	}
}

func TestInstallingAPageIsOneReviewAndOneYes(t *testing.T) {
	test.NewTempApp(t)
	win := test.NewTempWindow(t, nil)
	win.Resize(fyne.NewSize(900, 900))
	list := `[{"id":"days","title":"Days","canInstall":true,"actions":[{"name":"review","command":["pages","review","days"]},{"name":"install","label":"Install…","review":true,"command":["pages","install","days","--yes"]}]}]`
	f := newFakeCLI(t, map[string]string{
		"pages list --json":                              list,
		"pages review days --json":                       "@page-review.json",
		"pages install days --yes --shown abc123 --json": "!the disk is full",
	})
	now := func(work func() func()) { work()() }
	o := newOptionalPages(f.CLI, win, now, now, func() {})
	o.read(func() {})
	install := o.install(o.list[0])
	test.Tap(button(t, o.view, "Install…"))
	mustShow(t, review(t, install), "Install Days", "Notes what you did every few minutes", "The automation collect", "Every minute", "The plugin diary",
		"The dataset diary", "none of its providers is set up")
	test.Tap(button(t, review(t, install), "Install, Trust and Turn On"))
	mustShow(t, review(t, install), "the disk is full")
	f.answer(t, "pages install days --yes --shown abc123 --json", "{}")
	f.answer(t, "pages list --json", `[{"id":"days","title":"Days","installed":true,"actions":[{"name":"uninstall","label":"Uninstall…","command":["pages","uninstall","days"],"confirm":{"title":"Uninstall Days?","text":""}}]}]`)
	test.Tap(button(t, review(t, install), "Install, Trust and Turn On"))
	if install.dialog != nil || len(buttons(o.view, "Uninstall…")) != 1 {
		t.Fatalf("once it's installed: %s", strings.Join(texts(o.view), "\n"))
	}
}
