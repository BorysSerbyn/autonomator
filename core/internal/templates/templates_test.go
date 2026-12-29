package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

type routineForm struct{}

func (routineForm) Noun() string                         { return "routine" }
func (routineForm) Required() bool                       { return false }
func (routineForm) ListedAlone() bool                    { return true }
func (routineForm) DescriptionFiles() []string           { return nil }
func (routineForm) Read(*Template, string, string) error { return nil }

type parsingForm struct{ routineForm }

func (parsingForm) Read(t *Template, path, text string) error {
	_, err := automations.Parse(t.Name, path, text)
	return err
}

func fixture(t *testing.T) string {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "personal", "digest.prompt"), `---
description: Finds open requests
autonomator.parameters:
  - {name: lookback, type: duration, default: 72h, description: How far back}
  - {name: channel, type: string, description: Chat channel ID}
---
Look back {{lookback}} in {{channel}}.`)
	other := "linux"
	if prompts.Platform() == "linux" {
		other = "macos"
	}
	write(t, filepath.Join(dir, "projects", "acme", "elsewhere.prompt"), "---\nautonomator.platforms: ["+other+"]\n---\nhi")
	write(t, filepath.Join(dir, "general.prompt"), "---\ndescription: Top level\n---\nhi")
	return dir
}

func TestList(t *testing.T) {
	list, _, err := List(fixture(t), routineForm{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, tpl := range list {
		ids = append(ids, tpl.ID)
	}
	if got := strings.Join(ids, ","); got != "general,personal/digest,projects/acme/elsewhere" {
		t.Fatalf("ids = %s", got)
	}
	digest := list[1]
	if strings.Join(digest.Tags, "/") != "personal" || digest.Description != "Finds open requests" || len(digest.Params) != 2 ||
		!digest.Params[1].Required || digest.Params[0].Required {
		t.Fatalf("digest: %+v", digest)
	}
	if list[2].RunsHere() || !list[0].RunsHere() {
		t.Fatal("platform filtering wrong")
	}
	if len(list[0].Tags) != 0 {
		t.Fatalf("top-level template has no tags: %v", list[0].Tags)
	}
	if list[2].Project != "acme" || list[0].Project != "" || list[1].Project != "" {
		t.Fatalf("projects: %q %q %q", list[0].Project, list[1].Project, list[2].Project)
	}
	if got := Projects([]Template{{Project: "globex"}, {}, {Project: "acme"}, {Project: "globex"}}); len(got) != 2 || got[0] != "acme" {
		t.Errorf("projects %v", got)
	}
}

func TestFind(t *testing.T) {
	dir := fixture(t)
	if _, err := Find(dir, "personal/nope", routineForm{}); err == nil || !strings.Contains(err.Error(), "personal/digest") {
		t.Fatalf("unknown template should list what exists: %v", err)
	}
	tpl, err := Find(dir, "personal/digest", routineForm{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tpl.Source, "{{lookback}}") {
		t.Fatal("the template must keep its parameters")
	}
}

func TestABrokenTemplateIsSkippedAndSaid(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "x", "bad.prompt"), "---\nautonomator.nope: 1\n---\nhi")
	write(t, filepath.Join(dir, "x", "good.prompt"), "---\ndescription: fine\n---\nhi")
	list, skipped, err := List(dir, routineForm{})
	if err != nil || len(list) != 1 || list[0].Name != "good" || len(skipped) != 1 || !strings.Contains(skipped[0].Error(), "bad.prompt") {
		t.Fatalf("listed %+v, skipped %v: %v", list, skipped, err)
	}
}

func TestCheck(t *testing.T) {
	if err := Check("testdata/templates", parsingForm{}, nil); err != nil {
		t.Fatalf("the fixture: %v", err)
	}
	for name, body := range map[string]string{
		"no memories":  "---\ndescription: x\n---\nHello {{today}}.",
		"no time":      "---\ndescription: x\n---\nHello. {{> memories}}",
		"doesn't load": "---\nautonomator.schedul: daily\n---\nHello {{today}}. {{> memories}}",
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "personal", "x.prompt"), body)
		if err := Check(dir, parsingForm{}, nil); err == nil {
			t.Errorf("%s: passed", name)
		}
	}
	if err := Check(filepath.Join(t.TempDir(), "missing"), parsingForm{}, nil); err != nil {
		t.Fatalf("a missing folder has nothing to check: %v", err)
	}
}
