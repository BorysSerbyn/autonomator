package cli

import (
	"bufio"
	"bytes"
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
	askAboutPages(&prompt{in: bufio.NewReader(strings.NewReader("n\n\n")), out: &said},
		[]views.OptionalPage{page("notes", "Notes", false), page("there", "There", true), blocked, page("today", "Today", false)},
		func(id string) { took = append(took, id) })
	if !slices.Equal(took, []string{"today"}) {
		t.Fatalf("installed %v", took)
	}
	if s := said.String(); !strings.Contains(s, "Do you want Notes?") || !strings.Contains(s, "What Today does") || strings.Contains(s, "There") || !strings.Contains(s, "macOS only") || strings.Contains(s, "want Elsewhere") {
		t.Fatalf("asked %q", s)
	}
}
