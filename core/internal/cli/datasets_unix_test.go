//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const daysDataset = "version: 1\nfiles:\n  day:\n    path: days/*.json\n    keep: forever\n    schema: {type: object, required: [text], properties: {text: {type: string}}}\n"

func datasetFiles(t *testing.T, source string) string {
	t.Helper()
	return routineFiles(t, datasets.File, source, "", "")
}

func addDataset(t *testing.T, cfg, name string) {
	t.Helper()
	cliSays(t, cfg, "not trusted", "datasets", "add", name, "--from", datasetFiles(t, daysDataset))
	cliSays(t, cfg, "Trusted days", "datasets", "trust", name, "--yes")
}

func writesDay(t *testing.T, cfg, file, content string) (string, error) {
	t.Helper()
	return cliIn(t, cfg, content, "datasets", "files", "write", "days", file)
}

func TestADatasetTakesOnlyWhatFitsAndOutlivesItsDescription(t *testing.T) {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	enginetest.Daemon(t, cfg)
	cliSays(t, cfg, "not trusted", "datasets", "add", "days", "--from", datasetFiles(t, daysDataset))
	if out, err := writesDay(t, cfg, "days/mon.json", `{"text": "a"}`); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("written before it's trusted: %v\n%s", err, out)
	}
	cliSays(t, cfg, "Trusted days", "datasets", "trust", "days", "--yes")

	for _, day := range []string{"mon", "tue"} {
		if out, err := writesDay(t, cfg, "days/"+day+".json", `{"text":  "a"}`); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	if _, err := writesDay(t, cfg, "days/mon.json", `{"text": 1}`); err == nil || !strings.Contains(err.Error(), "doesn't fit day") {
		t.Fatalf("what doesn't fit was taken: %v", err)
	}
	if _, err := writesDay(t, cfg, "nights/mon.json", `{"text": "a"}`); err == nil || !strings.Contains(err.Error(), "days/*.json") {
		t.Fatalf("a file of no kind was taken: %v", err)
	}
	if out := mustCLI(t, cfg, "datasets", "files", "read", "days", "days/mon.json"); out != `{"text":  "a"}` {
		t.Fatalf("read %q", out)
	}
	paths := func(like ...string) (paths []string) {
		for _, f := range cliJSON[[]datasets.Entry](t, cfg, append([]string{"datasets", "files", "list", "days"}, like...)...) {
			paths = append(paths, f.Kind+" "+f.Path)
		}
		return paths
	}
	if all := paths(); !slices.Equal(all, []string{"day days/mon.json", "day days/tue.json"}) {
		t.Fatalf("listed %v", all)
	}
	if like := paths("days/m*.json"); !slices.Equal(like, []string{"day days/mon.json"}) {
		t.Fatalf("listed %v", like)
	}
	mustCLI(t, cfg, "datasets", "files", "delete", "days", "days/tue.json")
	cliFails(t, cfg, "has no file days/tue.json", "datasets", "files", "delete", "days", "days/tue.json")

	cliSays(t, cfg, "nothing deletes it any more", "datasets", "remove", "days")
	cliFails(t, cfg, "no dataset", "datasets", "files", "list", "days")
	addDataset(t, cfg, "days")
	if left := paths(); !slices.Equal(left, []string{"day days/mon.json"}) {
		t.Fatalf("after it was removed and added again: %v", left)
	}

	cliSays(t, cfg, "is version 2 now", "datasets", "update", "days", "--from", datasetFiles(t, strings.Replace(daysDataset, "version: 1", "version: 2", 1)))
	mustCLI(t, cfg, "datasets", "trust", "days", "--yes")
	if _, err := writesDay(t, cfg, "days/wed.json", `{"text": "a"}`); err == nil || !strings.Contains(err.Error(), "what's in it is version 1") {
		t.Fatalf("written beside files of another version: %v", err)
	}
	mustCLI(t, cfg, "datasets", "update", "days", "--from", datasetFiles(t, daysDataset))
	mustCLI(t, cfg, "datasets", "trust", "days", "--yes")
	if left := paths(); !slices.Equal(left, []string{"day days/mon.json"}) {
		t.Fatalf("with its version put back: %v", left)
	}
}

func TestAProgramRunsOnlyWhileItsDatasetCanBeUsed(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddProgram(t, a, "diary", "executable: ./prog\nwrites: true\ndatasets: [days]\n", "true\n", false)
	problemOf := func(name string) string {
		t.Helper()
		return problemsSaid(cliJSON[views.HookView](t, cfg, "automations", "show", name).Problems)
	}
	if is := problemOf("diary"); !strings.Contains(is, "the dataset days isn't installed") {
		t.Fatalf("with no dataset: %q", is)
	}
	mustCLI(t, cfg, "datasets", "add", "days", "--from", datasetFiles(t, daysDataset))
	if out := mustCLI(t, cfg, "automations", "trust", "diary", "--check"); !strings.Contains(out, "days/*.json, kept forever") {
		t.Fatalf("its review leaves out the dataset:\n%s", out)
	}
	cliSays(t, cfg, "Trusted its dataset days", "automations", "trust", "diary", "--yes", "--resume")
	mustCLI(t, cfg, "run", "diary")
	cliFails(t, cfg, "used by the automation diary", "datasets", "remove", "days")

	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	folder := cliJSON[views.DatasetView](t, cfg, "datasets", "show", "days").Folder
	must(t, os.MkdirAll(folder, 0o700))
	mustCLI(t, cfg, "run", "diary")
	if out, err := writesDay(t, cfg, "days/sun.json", `{"text": "a"}`); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	must(t, os.Chmod(folder, 0o500))
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	if out, err := writesDay(t, cfg, "days/mon.json", `{"text": "a"}`); err == nil {
		t.Fatalf("written to a folder that can't be:\n%s", out)
	}
	if is := problemOf("diary"); !strings.Contains(is, "the dataset days can't be written to") {
		t.Fatalf("with a dataset that can't be written: %q", is)
	}
	cliFails(t, cfg, "can't be written to", "run", "diary")
	cliFails(t, cfg, "can't be written to", "datasets", "files", "delete", "days", "days/sun.json")
	cliSays(t, cfg, "days/sun.json", "datasets", "files", "list", "days")
	cliSays(t, cfg, `{"text": "a"}`, "datasets", "files", "read", "days", "days/sun.json")
	must(t, os.Chmod(folder, 0o700))
	mustCLI(t, cfg, "run", "diary")
}

func TestAPromptReliesOnTheDatasetsOfItsPlugins(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	folder := filepath.Join(a.Layout.Plugins(), "diary")
	must(t, os.MkdirAll(folder, 0o700))
	must(t, os.WriteFile(filepath.Join(folder, "plugin.yaml"), []byte("command: ./server\ndatasets: [days]\n"), 0o600))
	saw := filepath.Join(t.TempDir(), "saw")
	must(t, os.WriteFile(filepath.Join(folder, "server"), []byte("#!/bin/sh\necho \"$"+programs.ConfigEnv+" $"+programs.AppEnv+"\" > '"+saw+"'\n"), 0o700))
	enginetest.WritePrompt(t, a.Layout.Automations(), "digest", "---\nautonomator.schedule: 0 9 * * *\nautonomator.servers: [diary]\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n")
	enginetest.FilesChanged(t, a)
	mustCLI(t, cfg, "datasets", "add", "days", "--from", datasetFiles(t, daysDataset))
	cliSays(t, cfg, "Trusted its dataset days", "automations", "trust", "digest", "--yes", "--resume")
	view := cliJSON[views.HookView](t, cfg, "automations", "show", "digest")
	if at := slices.IndexFunc(view.Dependencies, func(r views.DependencyRow) bool { return r.Dataset != nil }); at < 0 || view.Dependencies[at].By[0] != "its plugin diary" {
		t.Fatalf("what it relies on: %+v", view.Dependencies)
	}
	_, _ = cli(t, cfg, "plugins", "check", "diary")
	if raw, _ := os.ReadFile(saw); !strings.HasPrefix(string(raw), cfg+" /") {
		t.Fatalf("its server can't run the app's commands: %q", raw)
	}

	must(t, os.WriteFile(filepath.Join(a.Layout.Datasets(), "days", datasets.File), []byte("version: 1\n"), 0o600))
	enginetest.FilesChanged(t, a)
	if is := cliJSON[views.HookView](t, cfg, "automations", "show", "digest"); is.Health != runstatus.HealthError || !strings.Contains(problemsSaid(is.Problems), "the dataset days doesn't load") {
		t.Fatalf("with a dataset that doesn't load: %s %q", is.Health, problemsSaid(is.Problems))
	}
	cliFails(t, cfg, "the dataset days doesn't load", "run", "digest")
}
