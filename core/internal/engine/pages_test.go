//go:build unix

package engine

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

func withAPage(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	writeTemplateFile(t, filepath.Join(dir, "work", "ticks", templates.ManifestFile), "description: Ticks\n")
	writeTemplateFile(t, filepath.Join(dir, "work", "ticks", "stream.yaml"), "executable: ./run\nmode: poll\ninterval: 5m\nevents:\n  tick: A tick\n")
	writeTemplateExe(t, filepath.Join(dir, "work", "ticks", "run"), "#!/bin/sh\ntrue\n")
	writeTemplateFile(t, filepath.Join(dir, "work", "counts", templates.ManifestFile), "description: Counts ticks\n")
	writeTemplateFile(t, filepath.Join(dir, "work", "counts", "hook.yaml"), "executable: ./run\nwrites: false\non: {stream: ticks, type: tick}\n")
	writeTemplateExe(t, filepath.Join(dir, "work", "counts", "run"), "#!/bin/sh\ntrue\n")
	wasDir, wasPages, wasRegistry := product.TemplatesDir, product.Pages, settings.Registry
	t.Cleanup(func() { product.TemplatesDir, product.Pages, settings.Registry = wasDir, wasPages, wasRegistry })
	product.TemplatesDir = dir
	product.Pages = []product.Page{{ID: "about", Title: "About", Icon: "person"}, {ID: "work", Title: "Work", Icon: "clock", Templates: []string{"work/counts"}}}
	settings.Registry = slices.Clone(settings.Registry)
	settings.AddPages(product.Pages)
	return testApp(t)
}

func shownPages(a *App) string {
	var ids []string
	for _, p := range PagesShown(a.Layout) {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, " ")
}

func TestAPageComesAndGoesWithWhatItWorksWith(t *testing.T) {
	a, ctx := withAPage(t), context.Background()
	if got := shownPages(a); got != "about" {
		t.Fatalf("before it's installed: %s", got)
	}
	for range 2 {
		done, err := a.installPageHere(ctx, "work", io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if len(done.Added)+len(done.Kept) != 2 || a.graph.automation("counts") == nil || shownPages(a) != "about work" {
			t.Fatalf("installed %+v, showing %s", done, shownPages(a))
		}
		if watched, err := a.graph.statusNow(); err != nil || len(watched.pages) != 2 {
			t.Fatalf("the status has %v (%v)", watched.pages, err)
		}
		gone, err := a.uninstallPageHere(ctx, "work")
		if err != nil || len(gone.Removed) != 2 || a.graph.automation("counts") != nil || shownPages(a) != "about" {
			t.Fatalf("uninstalled %+v (%v), showing %s", gone, err, shownPages(a))
		}
	}
}

func TestUninstallingAPageKeepsWhatSomethingElseUses(t *testing.T) {
	a, ctx := withAPage(t), context.Background()
	if _, err := a.installPageHere(ctx, "work", io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := a.installTemplateNamed(ctx, templateInstallAct{ID: "work/counts", As: "mine"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	done, err := a.uninstallPageHere(ctx, "work")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done.Kept, []string{"stream ticks"}) || a.graph.automation("mine") == nil || a.graph.automation("counts") != nil {
		t.Fatalf("%+v", done)
	}
}

func TestOnlyAPageWithTemplatesIsInstalled(t *testing.T) {
	a := withAPage(t)
	for _, id := range []string{"about", "nowhere"} {
		if _, err := a.installPageHere(context.Background(), id, io.Discard); err == nil {
			t.Errorf("installed %s", id)
		}
	}
}
