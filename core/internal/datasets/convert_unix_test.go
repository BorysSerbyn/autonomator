//go:build unix

package datasets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func withScript(t *testing.T, script string) Definition {
	t.Helper()
	d := parsed(t, strings.Replace(captures, "version: 2", "version: 2\nmigrate: ./migrate", 1))
	d.Migrate = filepath.Join(t.TempDir(), "migrate")
	if err := os.WriteFile(d.Migrate, []byte("#!/bin/sh\nset -e\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	var err error
	if d.Checksum, err = programs.Checksum(d.Migrate); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestAConversionKeepsEachFilesAgeAndTheFilesAsTheyWere(t *testing.T) {
	f, was := Folder(filepath.Join(t.TempDir(), "elsewhere")), parsed(t, strings.NewReplacer("version: 2", "version: 1", "captures/*.json", "screens/*.json", "[text]", "[said]").Replace(captures))
	if err := os.Symlink(t.TempDir(), string(f)); err != nil {
		t.Fatal(err)
	}
	holding(t, f, was)
	put(t, f, "v1/files/screens/a.json", `{"said": "a"}`, day)
	put(t, f, "v1/files/notes/b.json", `{"said": "b"}`, 9*day)
	put(t, f, ".converting-1/files/by-a-crash.json", "{}", day)
	put(t, f, "v1/converted.json", "[]", day)
	if l := looked(t, f, was, nil); !l.AllFits(was) || len(l.Moves) != 0 {
		t.Fatalf("after a crash just before the last one took effect: %+v", l)
	}
	to := withScript(t, `test "$1" = 1
mkdir captures
for file in notes/*.json; do sed s/said/text/ "$file" > new && mv new "$file"; done
sed s/said/text/ screens/a.json > captures/a.json
touch -r screens/a.json captures/a.json
rm -r screens
`)
	c, err := f.Convert(t.Context(), 1, to)
	if err != nil {
		t.Fatal(err)
	}
	put(t, f, "v1/files/notes/meanwhile.json", `{"said": "c"}`, 0)
	put(t, f, "v2/files/notes/early.json", fits, 0)
	put(t, f, "v2/.DS_Store", "", 0)
	if held, err := f.Held(); err != nil || held.Version != 1 {
		t.Fatalf("before it takes effect it holds %+v, %v", held, err)
	}
	if err := c.TakeEffect(); err != nil {
		t.Fatal(err)
	}
	if held, err := f.Held(); err != nil || held.Version != 2 || !held.Fits(to) {
		t.Fatalf("it holds %+v, %v", held, err)
	}
	if l := tidied(t, f, to, nil); !l.AllFits(to) {
		t.Fatalf("what's left of the one before holds it back: %+v", l)
	}
	all, err := f.List(to, "")
	if err != nil || len(all) != 2 {
		t.Fatalf("listed %+v, %v", all, err)
	}
	for i, age := range []time.Duration{day, 9 * day} {
		if is := time.Since(all[i].ModifiedAt); is < age || is > age+time.Hour {
			t.Errorf("%s is %s old, not %s", all[i].Path, is, age)
		}
		if content, err := f.Read(to, all[i].Path); err != nil || !strings.Contains(string(content), "text") {
			t.Errorf("%s: %s, %v", all[i].Path, content, err)
		}
	}
	holds(t, f, "set-aside/v1/files/notes/meanwhile.json", "set-aside/v2/.DS_Store", "set-aside/v2/files/notes/early.json",
		"v1/converted.json", "v1/dataset.yaml", "v1/files/notes/b.json", "v1/files/screens/a.json",
		"v2/dataset.yaml", "v2/files/captures/a.json", "v2/files/notes/b.json")
	if raw, _ := os.ReadFile(f.at("v1/files/notes/b.json")); string(raw) != `{"said": "b"}` {
		t.Fatalf("version 1 has %s", raw)
	}
}

func TestAConversionThatFailsLeavesTheFilesAsTheyWere(t *testing.T) {
	for why, script := range map[string]string{
		"exited with status 3: can't": "echo '{}' > captures/a.json\necho \"can't\" >&2\nexit 3\n",
		"doesn't fit capture":         "echo '{}' > captures/a.json\n",
		"keeps no such file":          "mv captures/a.json a.json\n",
		"touch -r":                    "cp captures/a.json captures/b.json\nrm captures/a.json\n",
	} {
		f := Folder(t.TempDir())
		holding(t, f, parsed(t, strings.Replace(captures, "version: 2", "version: 1", 1)))
		put(t, f, "v1/files/captures/a.json", fits, day)
		if _, err := f.Convert(t.Context(), 1, withScript(t, script)); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
		raw, _ := os.ReadFile(f.at("v1/files/captures/a.json"))
		if is := inFolder(t, f); !slices.Equal(is, []string{"v1/dataset.yaml", "v1/files/captures/a.json"}) || string(raw) != fits {
			t.Errorf("%s: left %v, with %s", why, is, raw)
		}
	}
}
