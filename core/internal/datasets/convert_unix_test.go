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

func TestAConversionKeepsEachFilesAgeAndACopy(t *testing.T) {
	f, was := Folder(t.TempDir()), parsed(t, strings.NewReplacer("version: 2", "version: 1", "captures/*.json", "screens/*.json", "[text]", "[said]").Replace(captures))
	put(t, f, "v1/screens/a.json", `{"said": "a"}`, day)
	put(t, f, "v1/notes/b.json", `{"said": "b"}`, 9*day)
	put(t, f, ".converting-1/files/by-a-crash.json", "{}", day)
	to := withScript(t, `test "$1" = 1
mkdir captures
for file in notes/*.json; do sed s/said/text/ "$file" > new && mv new "$file"; done
sed s/said/text/ screens/a.json > captures/a.json
touch -r screens/a.json captures/a.json
rm -r screens
`)
	c, err := f.Convert(t.Context(), 1, &was, to)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := f.Version(1); v != 1 || err != nil {
		t.Fatalf("before it takes effect it's version %d, %v", v, err)
	}
	put(t, f, "v1/notes/meanwhile.json", `{"said": "c"}`, 0)
	put(t, f, "v2/notes/early.json", fits, 0)
	if v, err := f.Version(1); v != 1 || err != nil {
		t.Fatalf("with a file that came before it, it's version %d, %v", v, err)
	}
	if err := c.TakeEffect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v, err := f.Version(1); v != 2 || err != nil {
		t.Fatalf("it's version %d, %v", v, err)
	}
	if l := tidied(t, f, to, nil); !l.AllFits(to) || !slices.Equal(l.Others, []int{1}) {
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
	is := inFolder(t, f)
	copied, _, _ := strings.Cut(strings.TrimPrefix(is[0], "copies/"), "/")
	in := "copies/" + copied
	if !slices.Equal(is, []string{in + "/dataset.yaml", in + "/files/notes/b.json", in + "/files/screens/a.json", "set-aside/v1/notes/meanwhile.json", "set-aside/v2/notes/early.json", "v2/captures/a.json", "v2/notes/b.json"}) {
		t.Fatalf("in its folder: %v", is)
	}
	if raw, _ := os.ReadFile(f.at(in + "/files/notes/b.json")); string(raw) != `{"said": "b"}` {
		t.Fatalf("the copy has %s", raw)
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
		put(t, f, "v1/captures/a.json", fits, day)
		if _, err := f.Convert(t.Context(), 1, nil, withScript(t, script)); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
		raw, _ := os.ReadFile(f.at("v1/captures/a.json"))
		if is := inFolder(t, f); !slices.Equal(is, []string{"v1/captures/a.json"}) || string(raw) != fits {
			t.Errorf("%s: left %v, with %s", why, is, raw)
		}
	}
}
