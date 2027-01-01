package autonomator

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

var good = App{Name: "Acme Autonomator", Command: "acme-auto", Folder: "acme-auto", BundlePrefix: "com.acme", ReleaseRepo: "acme/autonomator"}

func TestValidate(t *testing.T) {
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	unreleased := good
	unreleased.ReleaseRepo = ""
	if err := unreleased.Validate(); err != nil {
		t.Fatal(err)
	}
	paged := good
	paged.Pages, paged.Landing = []Page{{ID: "today", Title: "Today", Icon: "clock", Menu: true}}, "today"
	if err := paged.Validate(); err != nil {
		t.Fatal(err)
	}
	paged.Pages[0].Templates, paged.Pages[0].Copies = []string{"x/y"}, []string{"x/z"}
	if err := paged.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(a *App){
		"no name":      func(a *App) { a.Name = " " },
		"bad command":  func(a *App) { a.Command = "Acme Auto" },
		"bad folder":   func(a *App) { a.Folder = "" },
		"no prefix":    func(a *App) { a.BundlePrefix = "" },
		"bad repo":     func(a *App) { a.ReleaseRepo = "autonomator" },
		"nested repo":  func(a *App) { a.ReleaseRepo = "acme/x/y" },
		"bad bug repo": func(a *App) { a.BugReports = "acme" },
		"bad page ID":  func(a *App) { a.Pages = []Page{{ID: "To Day", Title: "Today", Icon: "clock"}} },
		"two pages with one ID": func(a *App) {
			a.Pages = []Page{{ID: "today", Title: "Today", Icon: "clock"}, {ID: "today", Title: "Again", Icon: "eye"}}
		},
		"a page with no title": func(a *App) { a.Pages = []Page{{ID: "today", Icon: "clock"}} },
		"an unknown icon":      func(a *App) { a.Pages = []Page{{ID: "today", Title: "Today", Icon: "sun"}} },
		"copies on a page that stays": func(a *App) {
			a.Pages = []Page{{ID: "today", Title: "Today", Icon: "clock", Copies: []string{"x/y"}}}
		},
		"copies of what a page works with": func(a *App) {
			a.Pages = []Page{{ID: "today", Title: "Today", Icon: "clock", Templates: []string{"x/y"}, Copies: []string{"x/y"}}}
		},
		"landing nowhere": func(a *App) { a.Landing = "today" },
	} {
		a := good
		change(&a)
		if err := a.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestApply(t *testing.T) {
	saved := []*string{&product.Name, &product.Command, &product.Folder, &product.BundlePrefix, &product.ReleaseRepo, &product.BugReports,
		&product.TeamID, &product.Version, &product.SourceDir, &product.TemplatesDir, &product.ReleaseAPI, &product.ReleaseWeb,
		&bundlePrefix, &version, &releaseWeb}
	before := make([]string, len(saved))
	for i, p := range saved {
		before[i] = *p
	}
	wasPublic := product.PublicReleases
	t.Cleanup(func() {
		for i, p := range saved {
			*p = before[i]
		}
		product.PublicReleases = wasPublic
	})

	bundlePrefix, version = "ci.test", "1.2.3"
	good.apply()
	got := strings.Join([]string{product.Name, product.Command, product.Folder, product.BundleID(), product.KeychainService(),
		product.ReleaseRepo, product.Version}, ",")
	want := "Acme Autonomator,acme-auto,acme-auto,ci.test.acme-auto,ci.test.acme-auto,acme/autonomator,1.2.3"
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if product.PublicReleases {
		t.Fatal("an app's releases are public by default")
	}
	public := good
	public.PublicReleases, releaseWeb = true, "http://releases.test"
	public.apply()
	if !product.PublicReleases || product.ReleaseWeb != "http://releases.test" {
		t.Fatalf("public app: %v %s", product.PublicReleases, product.ReleaseWeb)
	}
	if product.BugReports != "" {
		t.Fatalf("an app takes bug reports by default: %s", product.BugReports)
	}
	reports := good
	reports.BugReports = "acme/issues"
	if err := reports.Validate(); err != nil {
		t.Fatal(err)
	}
	reports.apply()
	if product.BugReports != "acme/issues" {
		t.Fatalf("bug reports: %s", product.BugReports)
	}
}

func TestCheckTemplates(t *testing.T) {
	for _, dir := range []string{t.TempDir(), filepath.Join("..", "..", "templates")} {
		if err := CheckTemplates(dir); err != nil {
			t.Fatal(err)
		}
	}
}
