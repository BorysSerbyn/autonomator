package datasets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const notes = `
version: 1
files:
  note:
    path: notes/*/*.json
    keep: forever
    schema: {type: object, required: [text], additionalProperties: false, properties: {text: {type: string}, day: {const: 2026-01-31}}}
  report:
    path: reports/*.json
    keep: forever
    schema: {type: object}
`

func TestAFileThatPromisesWhatNothingDoesIsRefused(t *testing.T) {
	for _, c := range []struct{ was, is, why string }{
		{"version: 1", "", "version is required"},
		{"keep: forever", "keep: 30m", "at least 1h"},
		{"keep: forever", "keep: a while", "such as 14d"},
		{"    keep: forever\n    schema: {type: object}\n", "    schema: {type: object}\n", "keep"},
		{"version: 1", "version: 1\nmigrate: ./migrate", "none before version 1"},
		{"version: 1", "version: 2\nmigrate: ./dataset.yaml", "can't be called"},
		{"path: reports/*.json", "path: notes/2026-*/late-*.json", "could be both"},
		{"path: reports/*.json", "path: Notes/today/*.json", "could be both"},
		{"path: reports/*.json", "path: reports/**.json", "at most one *"},
		{"path: reports/*.json", "path: reports/{day}.json", "only * stands for anything"},
		{"path: reports/*.json", "path: ../*.json", "inside the dataset"},
		{"path: reports/*.json", "path: reports/*.md", "doesn't end in .json"},
		{"schema: {type: object}", "schema: {type: object, properties: {at: {tpye: string}}}", "nothing checks tpye"},
		{"schema: {type: object}", "schema: {anyOf: [{items: {format: date}}]}", "nothing checks format"},
		{"schema: {type: object}", "schema: {type: objects}", "nothing checks type objects"},
		{"schema: {type: object}", "schema: {$ref: 'https://example.com/a.json'}", "schema"},
		{"schema: {type: object}", "schema: {$schema: 'http://json-schema.org/draft-04/schema#'}", "version"},
		{"schema: {type: object}", "schema:", "schema is required"},
	} {
		source := strings.Replace(notes, c.was, c.is, 1)
		if source == notes {
			t.Fatalf("%q isn't replaced", c.was)
		}
		if _, err := Parse("notes", File, source); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%q: want it refused with %q, got %v", c.is, c.why, err)
		}
	}
}

func TestOnlyWhatFitsAKindIsKept(t *testing.T) {
	d, err := Parse("notes", File, notes)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ file, content, why string }{
		{"notes/a/b.json", `{"text": "hi", "day": "2026-01-31"}`, ""},
		{"notes/a/b.json", `{"text": 1}`, "text"},
		{"notes/a/b.json", `{"text": "hi", "more": 1}`, "more"},
		{"notes/a/b.json", `{"text": "hi"} {}`, "isn't JSON"},
		{"notes/a/b.json", `{"text": "` + strings.Repeat("a", MaxSize) + `"}`, "512 KB"},
		{"notes/a.json", `{"text": "hi"}`, "it keeps note (notes/*/*.json), report"},
		{"notes/../reports/b.json", `{}`, "inside the dataset"},
		{"/reports/b.json", `{}`, "inside the dataset"},
		{"reports/.b.json", `{}`, "begins with a dot"},
		{`reports/a\b.json`, `{}`, "can't have any of"},
	} {
		_, err := d.Fits(c.file, []byte(c.content))
		if (err == nil) != (c.why == "") || err != nil && !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: want %q, got %v", c.file, c.why, err)
		}
	}
}

func TestNothingOutsideADatasetIsReachedThroughALink(t *testing.T) {
	d, err := Parse("notes", File, notes)
	if err != nil {
		t.Fatal(err)
	}
	outside, f := t.TempDir(), Folder(t.TempDir())
	secret := filepath.Join(outside, "secret.json")
	if err := os.WriteFile(secret, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(f.Of(1), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.Of(1), "reports")); err != nil {
		t.Skip(err)
	}
	if _, err := f.Read(d, "reports/secret.json"); err == nil {
		t.Error("read through a link")
	}
	if err := f.Delete(d, "reports/secret.json"); err == nil {
		t.Error("deleted through a link")
	}
	staged, err := f.Stage([]byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Place(d, "reports/new.json", staged); err == nil {
		t.Error("wrote through a link")
	}
	if left, _ := os.ReadDir(outside); len(left) != 1 {
		t.Errorf("what's outside changed: %v", left)
	}
}

func TestAListIsWholeWhileFoldersEmptyUnderIt(t *testing.T) {
	d, err := Parse("notes", File, notes)
	if err != nil {
		t.Fatal(err)
	}
	f := Folder(t.TempDir())
	write := func(file string) {
		staged, err := f.Stage([]byte(`{"text": "hi"}`))
		if err == nil {
			err = f.Place(d, file, staged)
		}
		if err != nil {
			t.Error(err)
		}
	}
	write("notes/z/stays.json")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 500 {
			write("notes/a/goes.json")
			if err := f.Delete(d, "notes/a/goes.json"); err != nil {
				t.Error(err)
			}
		}
	}()
	for {
		all, err := f.List(d, "notes/z/*.json")
		if err != nil || len(all) != 1 {
			t.Fatalf("listed %v, %v", all, err)
		}
		if v, err := f.Version(0); v != 1 || err != nil {
			t.Fatalf("version %d, %v", v, err)
		}
		select {
		case <-done:
			return
		default:
		}
	}
}
