//go:build unix

package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

const countsTicks = "executable: ./run\nwrites: false\non: {stream: ticks, type: tick}\n"

func withPages(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	program := func(at, file, body string) {
		writeTemplateFile(t, filepath.Join(dir, at, templates.ManifestFile), "description: "+at+"\n")
		writeTemplateFile(t, filepath.Join(dir, at, file), body)
		writeTemplateExe(t, filepath.Join(dir, at, "run"), "#!/bin/sh\ntrue\n")
	}
	program("work/ticks", "stream.yaml", "executable: ./run\nmode: poll\ninterval: 5m\nevents:\n  tick: A tick\n")
	program("work/counts", "hook.yaml", countsTicks)
	program("work/sums", "hook.yaml", countsTicks)
	program("work/chat", "plugin.yaml", "description: Chat\nurl: https://chat.example/mcp\n")
	wasDir, wasPages := product.TemplatesDir, product.Pages
	t.Cleanup(func() { product.TemplatesDir, product.Pages = wasDir, wasPages })
	product.TemplatesDir = dir
	product.Pages = []product.Page{{ID: "about", Title: "About", Icon: "person"},
		{ID: "work", Title: "Work", Icon: "clock", Templates: []string{"work/counts", "work/chat"}},
		{ID: "team", Title: "Team", Icon: "person", Templates: []string{"work/counts", "work/sums"}}}
	return testApp(t)
}

func installsPage(t *testing.T, a *App, id string) PageChanged {
	t.Helper()
	return ok(a.installPageHere(t.Context(), id, io.Discard))(t)
}

func uninstallsPage(t *testing.T, a *App, id string) PageChanged {
	t.Helper()
	return ok(a.uninstallPageHere(t.Context(), id))(t)
}

func installsItself(t *testing.T, a *App, template, as string) {
	t.Helper()
	ok(a.installTemplateNamed(t.Context(), templateInstallAct{ID: template, As: as}, io.Discard))(t)
}

func pageRow(t *testing.T, a *App, id string) PageFacts {
	t.Helper()
	rows := ok(asked(a).OptionalPages(t.Context()))(t)
	return rows[slices.IndexFunc(rows, func(p PageFacts) bool { return p.ID == id })]
}

func whatsThere(a *App) string {
	var keys []string
	for o := range all[needsTrust](a.graph) {
		if hasFile(o) {
			keys = append(keys, o.Key())
		}
	}
	slices.Sort(keys)
	return strings.Join(keys, " ")
}

func shownPages(a *App) string {
	var ids []string
	for _, p := range PagesShown(a.Layout) {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, " ")
}

func TestAPageComesAndGoesWithWhatItWorksWith(t *testing.T) {
	a := withPages(t)
	if got := shownPages(a); got != "about" {
		t.Fatalf("before it's installed: %s", got)
	}
	for range 2 {
		if done := installsPage(t, a, "work"); len(done.Added) != 3 || whatsThere(a) != "automation:counts plugin:chat stream:ticks" || shownPages(a) != "about work" {
			t.Fatalf("installed %+v, showing %s with %s", done, shownPages(a), whatsThere(a))
		}
		if watched, err := a.graph.statusNow(); err != nil || len(watched.pages) != 2 {
			t.Fatalf("the status has %v (%v)", watched.pages, err)
		}
		if done := uninstallsPage(t, a, "work"); len(done.Removed) != 3 || whatsThere(a) != "" || shownPages(a) != "about" {
			t.Fatalf("uninstalled %+v, showing %s with %s", done, shownPages(a), whatsThere(a))
		}
	}
}

func TestUninstallingAPageKeepsWhatItDidntAddOrSomethingElseNeeds(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after func(t *testing.T, a *App)
		stays         string
	}{
		"installed by hand before": {before: func(t *testing.T, a *App) { installsItself(t, a, "work/chat", "") }, stays: "plugin:chat"},
		"used by one of mine":      {after: func(t *testing.T, a *App) { installsItself(t, a, "work/counts", "mine") }, stays: "automation:mine stream:ticks"},
		"with an account of mine": {after: func(t *testing.T, a *App) {
			ok(a.defineHere(t.Context(), defineAct{Store: Plugins.Name(), Name: "chat-work", Text: "accountOf: chat\n", howDefined: howDefined{Unapproved: true}}, io.Discard))(t)
		}, stays: "plugin:chat plugin:chat-work"},
		"shared with another page": {after: func(t *testing.T, a *App) { installsPage(t, a, "team") }, stays: "automation:counts automation:sums stream:ticks"},
		"put there by hand after the page's went": {after: func(t *testing.T, a *App) {
			folder := filepath.Dir(ok(a.find(Hooks, "counts"))(t).Path())
			ok(0, os.RemoveAll(folder))(t)
			told(t, a)
			if row := pageRow(t, a, "work"); !row.Installed || !slices.Equal(row.Missing, []string{"automation counts"}) {
				t.Fatalf("one of its automations deleted by hand: %+v", row)
			}
			writeTemplateExe(t, filepath.Join(folder, "run"), "#!/bin/sh\necho mine\n")
			writeTemplateFile(t, filepath.Join(folder, "hook.yaml"), countsTicks)
			told(t, a)
		}, stays: "automation:counts stream:ticks"},
	} {
		t.Run(name, func(t *testing.T) {
			a := withPages(t)
			if tc.before != nil {
				tc.before(t, a)
			}
			installsPage(t, a, "work")
			if tc.after != nil {
				tc.after(t, a)
			}
			if done := uninstallsPage(t, a, "work"); whatsThere(a) != tc.stays || strings.Contains(shownPages(a), "work") {
				t.Fatalf("%+v left %s, showing %s", done, whatsThere(a), shownPages(a))
			}
		})
	}
}

func TestTheLastOfTwoPagesTakesWhatTheyShared(t *testing.T) {
	a := withPages(t)
	installsPage(t, a, "work")
	installsPage(t, a, "team")
	uninstallsPage(t, a, "work")
	uninstallsPage(t, a, "team")
	if whatsThere(a) != "" {
		t.Fatalf("left %s", whatsThere(a))
	}
}

func TestARefusedUninstallRemovesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		does func(t *testing.T, a *App)
		says string
	}{
		"one of its automations runs": {func(t *testing.T, a *App) {
			ok(0, a.change(&changeOf[*automation]{a.graph.automation("counts"), func(n *automation) error {
				n.notes(history.Entry{Run: runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning}}, nil)
				return nil
			}}))(t)
		}, "counts has a run going"},
		"one of mine relies on its automation": {func(t *testing.T, a *App) {
			writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\nautonomator.relies-on: [counts]\n")
			told(t, a)
		}, "counts is used by the automation brief"},
		"the config can't be read": {func(t *testing.T, a *App) {
			writeFile(t, a.Layout.Config(), "settings: [\n")
			told(t, a)
			if watched, err := a.graph.statusNow(); err != nil || watched.pages != nil {
				t.Fatalf("the status says which pages are there: %v (%v)", watched.pages, err)
			}
		}, "config"},
	} {
		t.Run(name, func(t *testing.T) {
			a := withPages(t)
			installsPage(t, a, "work")
			tc.does(t, a)
			before := whatsThere(a)
			if _, err := a.uninstallPageHere(t.Context(), "work"); err == nil || !strings.Contains(err.Error(), tc.says) || whatsThere(a) != before {
				t.Fatalf("%v: had %s, has %s", err, before, whatsThere(a))
			}
		})
	}
}

func TestInstallingAPageNeverTakesMineForItsOwn(t *testing.T) {
	a := withPages(t)
	mine := func(store Store, name, file, body string) {
		folder := filepath.Join(t.TempDir(), name)
		writeTemplateExe(t, filepath.Join(folder, "run"), "#!/bin/sh\necho mine\n")
		writeTemplateFile(t, filepath.Join(folder, file), body)
		ok(a.defineHere(t.Context(), readOf(t, a, store, name, filepath.Join(folder, file)), io.Discard))(t)
	}
	mine(Streams, "ticks", "stream.yaml", "executable: ./run\nmode: poll\ninterval: 9m\nevents:\n  tick: Mine\n")
	if done := installsPage(t, a, "work"); !slices.ContainsFunc(done.Kept, func(k KeptInstalled) bool { return k.Name == "ticks" && k.Another }) {
		t.Fatalf("nothing says the stream isn't the page's: %+v", done)
	}
	mine(Hooks, "sums", "hook.yaml", countsTicks)
	before := whatsThere(a)
	if _, err := a.installPageHere(t.Context(), "team", io.Discard); err == nil || !strings.Contains(err.Error(), "sums isn't the one") || whatsThere(a) != before {
		t.Fatalf("%v, with %s", err, whatsThere(a))
	}
	if row := pageRow(t, a, "team"); row.Installed || row.Blocked.IsZero() {
		t.Fatalf("offered: %+v", row)
	}
}

func readOf(t *testing.T, a *App, store Store, name, from string) defineAct {
	t.Helper()
	x := defineAct{Store: store.Name(), Name: name, From: from}
	ok(0, x.readFrom(a.Layout, store))(t)
	return x
}

func TestAPageLeavesNoParameterEmpty(t *testing.T) {
	a := withPages(t)
	writeTemplateFile(t, filepath.Join(product.TemplatesDir, "work", "sums", templates.ManifestFile), "description: For {{who}}\nparams:\n  - {name: who, type: string, description: Whose}\n")
	writeTemplateFile(t, filepath.Join(product.TemplatesDir, "work", "sums", "hook.yaml"), "description: for {{who}}\n"+countsTicks)
	if _, err := a.installPageHere(context.Background(), "team", io.Discard); err == nil || !strings.Contains(err.Error(), "who") || whatsThere(a) != "" {
		t.Fatalf("%v, with %s", err, whatsThere(a))
	}
	if err := CheckPages(product.Pages, product.TemplatesDir); err == nil || !strings.Contains(err.Error(), "who") {
		t.Fatalf("found in the build: %v", err)
	}
	if err := CheckPages(product.Pages[:2], product.TemplatesDir); err != nil {
		t.Fatal(err)
	}
}

func TestAPageGetsWhatItLacks(t *testing.T) {
	a := withPages(t)
	installsPage(t, a, "work")
	ok(asked(a).Delete(Hooks, "counts"))(t)
	if row := pageRow(t, a, "work"); !row.Installed || !slices.Equal(row.Missing, []string{"automation counts"}) {
		t.Fatalf("%+v", row)
	}
	if done := installsPage(t, a, "work"); !slices.Equal(done.Added, []string{"automation counts"}) || len(pageRow(t, a, "work").Missing) > 0 {
		t.Fatalf("%+v", done)
	}
}

func TestOnlyWhatAPageListsIsOfferedWithIt(t *testing.T) {
	a := withPages(t)
	product.Pages = product.Pages[:2]
	product.Pages[1].Templates = []string{"work/counts"}
	var alone []string
	for _, row := range ok(a.templates(false))(t) {
		if !row.OfAPage {
			alone = append(alone, row.ID)
		}
	}
	if !slices.Equal(alone, []string{"work/chat", "work/sums"}) {
		t.Fatalf("offered without the page: %v", alone)
	}
}

func TestOnlyAPageWithTemplatesIsInstalled(t *testing.T) {
	a := withPages(t)
	for _, id := range []string{"about", "nowhere"} {
		if _, err := a.installPageHere(context.Background(), id, io.Discard); err == nil {
			t.Errorf("installed %s", id)
		}
	}
}
