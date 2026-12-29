package datasets

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const captures = `
version: 2
files:
  capture:
    path: captures/*.json
    keep: 2d
    schema: {type: object, required: [text]}
  note:
    path: notes/*.json
    keep: forever
    schema: {type: object, required: [text]}
`

func parsed(t *testing.T, source string) Definition {
	t.Helper()
	d, err := Parse("captures", File, source)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func put(t *testing.T, f Folder, file, content string, age time.Duration) {
	t.Helper()
	at, written := f.at(file), time.Now().Add(-age)
	if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o700), os.WriteFile(at, []byte(content), 0o600), os.Chtimes(at, written, written)); err != nil {
		t.Fatal(err)
	}
}

func inFolder(t *testing.T, f Folder) (files []string) {
	t.Helper()
	if err := fs.WalkDir(os.DirFS(string(f)), ".", func(file string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			files = append(files, file)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func tidied(t *testing.T, f Folder, by Definition, last *Look) *Look {
	t.Helper()
	l, err := f.LookThrough(t.Context(), by, last)
	if err != nil {
		t.Fatal(err)
	}
	for _, is := range l.Overdue {
		if err := f.DeleteOverdue(is); err != nil {
			t.Fatal(err)
		}
	}
	for _, other := range l.Others {
		if err := f.PutAway(t.Context(), other); err != nil {
			t.Fatal(err)
		}
	}
	for _, is := range l.Unfit {
		if err := f.SetAside(is); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

const (
	day  = 24 * time.Hour
	fits = `{"text": "a"}`
)

func TestOnlyWhatFitsIsDeletedAndTheRestIsSetAside(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	put(t, f, "v2/captures/old.json", fits, 3*day)
	put(t, f, "v2/captures/new.json", fits, day)
	put(t, f, "v2/notes/old.json", fits, 900*day)
	put(t, f, "v2/captures/broken.json", `{"text"`, day)
	put(t, f, "v2/notes/huge.json", `{"text": "`+strings.Repeat("a", MaxSize)+`"}`, day)
	put(t, f, "v2/stray.txt", "a", 3*day)
	put(t, f, "v2/captures/broken-and-over.json", `{"text"`, 3*day)
	put(t, f, "v2/notes/half-copied.json", `{"te`, 0)
	put(t, f, "v2/.stfolder/marker", "", 3*day)
	put(t, f, "v1/captures/restored.json", fits, 3*day)
	put(t, f, "set-aside/v2/stray.txt", "b", 3*day)
	put(t, f, ".writing-left", "a", day)
	put(t, f, ".writing-now", "a", 0)
	last := tidied(t, f, by, nil)
	if last.AllFits(by) {
		t.Error("it's said to fit, all of it")
	}
	left := []string{".writing-now", "set-aside/v1/captures/restored.json", "set-aside/v2/captures/broken.json", "set-aside/v2/notes/huge.json", "set-aside/v2/stray.txt", "set-aside/v2-2/stray.txt",
		"v2/.stfolder/marker", "v2/captures/new.json", "v2/notes/half-copied.json", "v2/notes/old.json"}
	if is := inFolder(t, f); !slices.Equal(is, left) {
		t.Fatalf("left:\n%s\nwant:\n%s", strings.Join(is, "\n"), strings.Join(left, "\n"))
	}
	aside, err := f.WhatsSetAside(t.Context(), &by)
	if err != nil || aside.Files != 5 {
		t.Fatalf("set aside: %+v, %v", aside, err)
	}

	put(t, f, "v2/captures/new.json", `{}`, day+time.Hour)
	put(t, f, "v2/notes/half-copied.json", fits, time.Hour)
	if l := tidied(t, f, by, last); len(l.Unfit) != 1 || l.Unfit[0].Path != "v2/captures/new.json" {
		t.Fatalf("one that changed since the last look: %+v", l.Unfit)
	}
	if l := tidied(t, f, by, last); !l.AllFits(by) {
		t.Fatalf("with nothing left that doesn't fit: %+v", l)
	}
}

func TestAFileWrittenAgainSinceTheLookIsLeftAlone(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	put(t, f, "v2/captures/a.json", fits, 3*day)
	put(t, f, "v2/notes/b.json", `{}`, 3*day)
	l, err := f.LookThrough(t.Context(), by, nil)
	if err != nil || len(l.Overdue) != 1 || len(l.Unfit) != 1 {
		t.Fatalf("%+v, %v", l, err)
	}
	put(t, f, "v2/captures/a.json", fits, 0)
	put(t, f, "v2/notes/b.json", fits, 0)
	if err := errors.Join(f.DeleteOverdue(l.Overdue[0]), f.SetAside(l.Unfit[0])); err != nil {
		t.Fatal(err)
	}
	if is := inFolder(t, f); !slices.Equal(is, []string{"v2/captures/a.json", "v2/notes/b.json"}) {
		t.Fatalf("left: %v", is)
	}
}

func TestACopyIsKeptByTheRulesItWasWrittenByAndNotForever(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	recent, old := "copies/"+copyOf(1, time.Now().Add(-day)), "copies/"+copyOf(1, time.Now().Add(-CopyKept))
	was := strings.NewReplacer("version: 2", "version: 1", "captures/*.json", "screens/*.json").Replace(captures)
	for _, in := range []string{recent, old} {
		put(t, f, in+"/dataset.yaml", was, day)
		put(t, f, in+"/files/screens/due.json", fits, 3*day)
		put(t, f, in+"/files/screens/not-yet.json", fits, day)
		put(t, f, in+"/files/notes/a.json", fits, 900*day)
	}
	tidied(t, f, by, nil)
	if is := inFolder(t, f); !slices.Equal(is, []string{recent + "/dataset.yaml", recent + "/files/notes/a.json", recent + "/files/screens/not-yet.json"}) {
		t.Fatalf("left: %v", is)
	}
	if _, err := os.Stat(f.at(old)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the old copy's folder: %v", err)
	}
}

func TestWhatsSetAsideGoesOnceTheTimeOfItsKindIsOver(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	was := "copies/" + copyOf(1, time.Now().Add(-day))
	put(t, f, was+"/dataset.yaml", strings.NewReplacer("version: 2", "version: 1", "captures/*.json", "screens/*.json").Replace(captures), day)
	stays := []string{"set-aside/v1/captures/no-such-kind-then.json", "set-aside/v1/screens/new.json", "set-aside/v2/captures/new.json", "set-aside/v2/notes/forever.json", "set-aside/v2/stray.txt", "set-aside/v3/captures/unknown-rules.json"}
	for _, file := range stays {
		age := 900 * day
		if strings.HasSuffix(file, "new.json") {
			age = day
		}
		put(t, f, file, "{}", age)
	}
	for _, file := range []string{"set-aside/v1/screens/old.json", "set-aside/v2/captures/old.json", "set-aside/v2-2/captures/old.json"} {
		put(t, f, file, "{}", 3*day)
	}
	tidied(t, f, by, nil)
	if is := inFolder(t, f); !slices.Equal(is, append([]string{was + "/dataset.yaml"}, stays...)) {
		t.Fatalf("left: %v", is)
	}
}

func TestAFilePastItsTimeStaysWhileTheRulesThatItDoesntFitAreNew(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	put(t, f, "v2/captures/old.json", `{}`, 3*day)
	l, err := f.LookThrough(t.Context(), by, nil)
	if err != nil || len(l.Overdue) != 0 || len(l.Unfit) != 1 {
		t.Fatalf("%+v, %v", l, err)
	}
}
