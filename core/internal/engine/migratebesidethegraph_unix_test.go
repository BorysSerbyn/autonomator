//go:build unix

package engine

import (
	"path/filepath"
	"testing"
)

func TestWhatWasKeptBesideTheGraphIsClearedAway(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"cli-versions.json", "cli-versions.json.lock", "plan-usage.json", "plan-usage.json.lock", filepath.Join("release-notes", "v8.10.0.json")} {
		writeFile(t, a.Layout.in(name), "{}")
	}
	writeFile(t, a.Layout.StatusLine(), "{}")
	a = asIfBefore(t, a, nothingKeptBesideTheGraph)
	for _, name := range formerCopies {
		if exists(a.Layout.in(name)) {
			t.Errorf("%s is still there", name)
		}
	}
	if !exists(a.Layout.StatusLine()) {
		t.Error("my own status line went with them")
	}
}
