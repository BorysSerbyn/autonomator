package cli

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestTheInstallerAsksAboutEachPageOnce(t *testing.T) {
	page := func(id, title string, installed bool) views.OptionalPage {
		return views.OptionalPage{Page: product.Page{ID: id, Title: title, Description: "What " + title + " does", Templates: []string{"x"}}, Installed: installed, CanInstall: !installed}
	}
	blocked := page("elsewhere", "Elsewhere", false)
	blocked.CanInstall, blocked.Note = false, "It runs on macOS only."
	var said bytes.Buffer
	var took []string
	offerEachPage(&said, []views.OptionalPage{page("notes", "Notes", false), page("there", "There", true), blocked, page("today", "Today", false)},
		func(id string) error {
			took = append(took, id)
			return errors.New("nothing changed")
		})
	if !slices.Equal(took, []string{"notes", "today"}) {
		t.Fatalf("asked about %v", took)
	}
	if s := said.String(); !strings.Contains(s, "nothing changed") || strings.Contains(s, "There") || !strings.Contains(s, "macOS only") {
		t.Fatalf("asked %q", s)
	}
}
