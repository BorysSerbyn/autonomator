//go:build unix

package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/templates"

	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemplateFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeTemplateExe(t *testing.T, path, body string) {
	t.Helper()
	writeTemplateFile(t, path, body)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func templateFolders(t *testing.T) string {
	dir := t.TempDir()
	writeTemplateExe(t, filepath.Join(dir, "github", "src", "gh.sh"), "#!/bin/sh\necho built\n")
	writeTemplateFile(t, filepath.Join(dir, "github", "gh-reviews", templates.ManifestFile), `description: Pull requests waiting for me
params:
  - {name: login, type: string, description: My GitHub login}
build:
  command: [cp, gh.sh, "{{output}}"]
  dir: ../src
`)
	writeTemplateFile(t, filepath.Join(dir, "github", "gh-reviews", "stream.yaml"), `executable: ./gh
mode: poll
interval: 5m
args: [author, "{{login}}"]
events:
  review.requested: A review is requested of me
`)
	writeTemplateFile(t, filepath.Join(dir, "github", "pr-review-requested", templates.ManifestFile), "description: Notifies me of a review request\n")
	writeTemplateFile(t, filepath.Join(dir, "github", "pr-review-requested", "hook.yaml"), `executable: ./gh
writes: false
args: [notify]
on: {stream: gh-reviews, type: review.requested}
`)
	writeTemplateExe(t, filepath.Join(dir, "github", "pr-review-requested", "gh"), "#!/bin/sh\ntrue\n")
	writeTemplateFile(t, filepath.Join(dir, "personal", "cleaner", templates.ManifestFile), "platforms: [macos, linux]\n")
	writeTemplateFile(t, filepath.Join(dir, "personal", "cleaner", "routine.yaml"), "description: Cleans\nexecutable: ./clean\nwrites: true\n")
	writeTemplateExe(t, filepath.Join(dir, "personal", "cleaner", "clean"), "#!/bin/sh\ntrue\n")
	writeTemplateFile(t, filepath.Join(dir, "personal", "digest.prompt"), "---\ndescription: d\nautonomator.outcome: {done: It did it., nothingToDo: []}\n---\n{{> memories}} {{today}}")
	return dir
}

func TestFolderTemplatesAreReadByTheirStores(t *testing.T) {
	dir := templateFolders(t)
	list, err := listTemplates(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range list {
		got = append(got, x.ID+":"+x.Kind)
	}
	if s := strings.Join(got, " "); s != "github/gh-reviews:stream github/pr-review-requested:hook personal/cleaner:program personal/digest:routine" {
		t.Fatalf("listed %s", s)
	}
	w, hook, prog := list[0], list[1], list[2]
	if w.Description != "Pull requests waiting for me" || len(w.Params) != 1 || !w.Params[0].Required || w.Build == nil ||
		!slices.Equal(hook.With, []string{w.ID}) || prog.Description != "Cleans" {
		t.Fatalf("%+v\n%+v\n%+v", w, hook, prog)
	}
	if err := CheckTemplates(dir); err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	desc, err := w.Stage(context.Background(), map[string]string{"login": "rick"}, tmp, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(desc)
	built, err := os.ReadFile(filepath.Join(filepath.Dir(desc), "gh"))
	if !strings.Contains(string(text), `args: [author, "rick"]`) || err != nil || string(built) != "#!/bin/sh\necho built\n" {
		t.Fatalf("staged %s, built %q %v", text, built, err)
	}
	if _, err := prog.Stage(context.Background(), nil, t.TempDir(), io.Discard); err != nil {
		t.Fatal(err)
	}

	w.Build = &templates.Build{Command: []string{"no-such-compiler", "-o", templates.OutputPlaceholder}}
	if _, err := w.Stage(context.Background(), nil, t.TempDir(), io.Discard); err == nil || !strings.Contains(err.Error(), "no-such-compiler, which isn't installed") {
		t.Fatalf("missing toolchain: %v", err)
	}
	w.Build = &templates.Build{Command: []string{"sh", "-c", "echo broken >&2; exit 1", templates.OutputPlaceholder}}
	if _, err := w.Stage(context.Background(), nil, t.TempDir(), io.Discard); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("failed build: %v", err)
	}
}

func TestTemplateFoldersAreChecked(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(dir string)
		want string
	}{
		"hook on a stream no template is": {func(dir string) {
			writeTemplateFile(t, filepath.Join(dir, "github", "pr-review-requested", "hook.yaml"), "executable: ./gh\nwrites: false\non: {stream: nope, type: x}\n")
		}, "no template is that stream"},
		"undeclared placeholder": {func(dir string) {
			writeTemplateFile(t, filepath.Join(dir, "personal", "cleaner", "routine.yaml"), "executable: ./clean\nwrites: true\nargs: [\"{{who}}\"]\n")
		}, "{{who}}"},
		"build outside": {func(dir string) {
			writeTemplateFile(t, filepath.Join(dir, "github", "gh-reviews", templates.ManifestFile), "params: [{name: login, type: string}]\nbuild: {command: [cp, gh.sh, \"{{output}}\"], dir: ../../..}\n")
		}, "outside the templates folder"},
		"two description files": {func(dir string) {
			writeTemplateFile(t, filepath.Join(dir, "personal", "cleaner", "stream.yaml"), "executable: ./clean\nmode: poll\n")
		}, "it has both"},
		"two that need each other": {func(dir string) {
			writeTemplateFile(t, filepath.Join(dir, "personal", "one.prompt"), "---\nautonomator.outcome: {done: x, nothingToDo: []}\nautonomator.relies-on: [two]\n---\n{{today}} {{> memories}}\n")
			writeTemplateFile(t, filepath.Join(dir, "personal", "two.prompt"), "---\nautonomator.outcome: {done: x, nothingToDo: []}\nautonomator.relies-on: [one]\n---\n{{today}} {{> memories}}\n")
		}, "need each other"},
	} {
		dir := templateFolders(t)
		tc.edit(dir)
		if err := CheckTemplates(dir); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
