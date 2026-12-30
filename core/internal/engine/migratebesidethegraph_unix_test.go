//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
)

func TestWhatWasKeptBesideTheGraphIsClearedAway(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"cli-versions.json", "cli-versions.json.lock", "plan-usage.json", "plan-usage.json.lock", filepath.Join("release-notes", "v8.10.0.json")} {
		writeFile(t, a.Layout.in(name), "{}")
	}
	a = asIfBefore(t, a, nothingKeptBesideTheGraph)
	for _, name := range formerCopies {
		if exists(a.Layout.in(name)) {
			t.Errorf("%s is still there", name)
		}
	}
}

func TestAStatusLineKeptInAFileIsCarriedByTheAppsOwn(t *testing.T) {
	a := testApp(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	settings, kept := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "settings.json"), a.Layout.formerStatusLinePath()
	writeFile(t, kept, `{"statusLine": {"type": "command", "command": "printf mine", "padding": 0}}`)
	shows := func() string {
		_, carried, _ := strings.Cut(string(must(os.ReadFile(settings))), "--"+statusline.WrapsFlag+" ")
		carried, _, _ = strings.Cut(carried, `"`)
		mine, told := ownOf(a).StatusLineSees([]byte("{}"), carried)
		told()
		return mine
	}
	a = asIfBefore(t, a, statusLineCarriesMine)
	if !exists(kept) {
		t.Fatal("dropped with nothing to carry it")
	}
	writeFile(t, settings, `{"statusLine": {"type": "command", "command": "'/x/autono' usage statusline"}}`)
	if was := shows(); was != "printf mine" {
		t.Errorf("shown before it's converted: %q", was)
	}
	a = asIfBefore(t, a, statusLineCarriesMine)
	if is := shows(); exists(kept) || is != "printf mine" {
		t.Errorf("shown once it's converted: %q (the file is there: %v)", is, exists(kept))
	}
	if err := ownOf(a).UninstallStatusLine(); err != nil {
		t.Fatal(err)
	}
	if b := string(must(os.ReadFile(settings))); !strings.Contains(b, `"command": "printf mine"`) || !strings.Contains(b, `"padding": 0`) {
		t.Errorf("not put back:\n%s", b)
	}
}
