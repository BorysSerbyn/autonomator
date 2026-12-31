package shell

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/ui"
)

func TestTheAppsOwnPagesComeFirstAndOpenLikeAnyOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme-auto")
	script := `#!/bin/sh
case "$*" in
  'paths --json') echo '{"sections":[],"pages":[{"id":"today","title":"Today","icon":"clock"},{"id":"team","title":"Team","icon":"person"}]}' ;;
  *) echo '{}' ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var visits []context.Context
	w := test.NewTempApp(t).NewWindow("Acme")
	s := New(cli.CLI{Path: path, Command: "acme-auto"}, w, now, never, empty, "Acme", DrawnPages{
		"today": func(whileShown context.Context) fyne.CanvasObject {
			visits = append(visits, whileShown)
			return widget.NewLabel("Everything today")
		},
	})
	w.SetContent(s.Content())

	s.Show(tray.Window{Kind: tray.PageWindow, Name: "today"})
	if got := labels(s.body); !slices.Contains(got, "Everything today") || w.Title() != "Acme" {
		t.Fatalf("the page shows %q, titled %q", got, w.Title())
	}
	var names []string
	for _, o := range s.sidebar.Objects {
		if b, ok := o.(*widget.Button); ok {
			names = append(names, b.Text)
		}
	}
	if want := []string{"Today", "Team", "Automations", "Notifications", "Setup", "Settings", "Updates"}; !slices.Equal(names, want) {
		t.Fatalf("the sidebar: %q", names)
	}
	if buttons(s.sidebar)["Today"].Importance != widget.HighImportance {
		t.Fatal("the page shown isn't marked in the sidebar")
	}

	test.Tap(buttons(s.sidebar)["Team"])
	if visits[0].Err() == nil {
		t.Fatal("a page goes on after it's left")
	}
	if got := labels(s.body); !slices.Contains(got, "This version of the window can't show this page.") {
		t.Fatalf("a page nothing draws shows %q", got)
	}
	s.Back()
	if len(visits) != 2 || visits[1].Err() != nil || !slices.Contains(labels(s.body), "Everything today") {
		t.Fatalf("Back to the page, visited %d times, shows %q", len(visits), labels(s.body))
	}
	s.Update(&contract.RunStatus{Nodes: make([]contract.RunStatusNode, 1), Pages: s.listedPages[1:]})
	if _, ok := s.Shown().(*ui.Hooks); !ok || visits[1].Err() == nil || buttons(s.sidebar)["Today"] != nil || buttons(s.sidebar)["Team"] == nil {
		t.Fatalf("with its page uninstalled, the window shows %T", s.Shown())
	}
	s.Update(&contract.RunStatus{Nodes: make([]contract.RunStatusNode, 1)})
	if buttons(s.sidebar)["Team"] == nil {
		t.Fatal("the pages go while there's no telling which are there")
	}
}
