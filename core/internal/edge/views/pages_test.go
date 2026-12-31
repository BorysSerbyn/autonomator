package views

import (
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func TestWhatAPageToInstallSays(t *testing.T) {
	page, missing := product.Page{Title: "Work"}, []string{"automation counts"}
	for name, tc := range map[string]struct {
		is         engine.PageFacts
		canInstall bool
		note       string
	}{
		"not installed":        {engine.PageFacts{Page: page, Missing: missing}, true, ""},
		"installed, all there": {engine.PageFacts{Page: page, Installed: true}, false, ""},
		"installed, one gone":  {engine.PageFacts{Page: page, Installed: true, Missing: missing}, true, "the automation counts, which you don't have"},
		"with one of mine":     {engine.PageFacts{Page: page, Kept: []engine.KeptInstalled{{Kind: "plugin", Name: "chat", Another: true}}}, true, "The plugin chat you have isn't"},
		"not on this OS":       {engine.PageFacts{Page: page, Missing: missing, Blocked: said.T("counts runs on macos")}, false, "counts runs on macos"},
	} {
		got := optionalPage(tc.is)
		if got.CanInstall != tc.canInstall || (got.Note == "") != (tc.note == "") || !strings.Contains(got.Note, tc.note) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
