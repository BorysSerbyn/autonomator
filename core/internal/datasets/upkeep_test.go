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

func holding(t *testing.T, f Folder, by Definition) {
	t.Helper()
	if err := f.WriteRules(by); err != nil {
		t.Fatal(err)
	}
}

func looked(t *testing.T, f Folder, by Definition, last *Look) *Look {
	t.Helper()
	held, err := f.Held()
	if err != nil || held == nil {
		t.Fatalf("it holds %+v, %v", held, err)
	}
	l, err := f.LookThrough(t.Context(), *held, by, last)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func tidied(t *testing.T, f Folder, by Definition, last *Look) *Look {
	t.Helper()
	l := looked(t, f, by, last)
	for _, m := range l.Moves {
		if err := f.MakeMove(m, by.Version); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func holds(t *testing.T, f Folder, want ...string) {
	t.Helper()
	if is := inFolder(t, f); !slices.Equal(is, want) {
		t.Fatalf("it holds:\n%s\nwant:\n%s", strings.Join(is, "\n"), strings.Join(want, "\n"))
	}
}

const (
	day  = 24 * time.Hour
	fits = `{"text": "a"}`
)

func TestOnlyWhatFitsStaysAndOnlyWhatsOverIsDeleted(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	holding(t, f, by)
	put(t, f, "v2/files/captures/old.json", fits, 3*day)
	put(t, f, "v2/files/captures/new.json", fits, day)
	put(t, f, "v2/files/notes/old.json", fits, 900*day)
	put(t, f, "v2/files/captures/broken.json", `{"text"`, day)
	put(t, f, "v2/files/captures/broken-and-over.json", `{"text"`, 3*day)
	put(t, f, "v2/files/notes/huge.json", `{"text": "`+strings.Repeat("a", MaxSize)+`"}`, day)
	put(t, f, "v2/files/stray.txt", "a", 3*day)
	put(t, f, "v2/files/notes/half-copied.json", `{"te`, 0)
	put(t, f, "v2/files/.stfolder/marker", "", 3*day)
	put(t, f, "v2/notes/one-folder-up.json", fits, day)
	put(t, f, "v1/files/notes/no-version.json", fits, day)
	put(t, f, "v3/files/notes/no-version.json", fits, day)
	put(t, f, "beside.json", fits, day)
	put(t, f, "set-aside/v2/files/stray.txt", "b", 3*day)
	put(t, f, ".writing-left", "a", day)
	put(t, f, ".writing-now", "a", 0)
	last := tidied(t, f, by, nil)
	if last.AllFits(by) {
		t.Error("it's said to fit, all of it")
	}
	holds(t, f, ".writing-now", "set-aside/beside.json", "set-aside/v1/files/notes/no-version.json", "set-aside/v2/files/captures/broken.json", "set-aside/v2/files/notes/huge.json",
		"set-aside/v2/files/stray.txt", "set-aside/v2/notes/one-folder-up.json", "set-aside/v2-2/files/stray.txt", "set-aside/v3/files/notes/no-version.json",
		"v2/dataset.yaml", "v2/files/.stfolder/marker", "v2/files/captures/new.json", "v2/files/notes/half-copied.json", "v2/files/notes/old.json")
	aside, err := f.WhatsSetAside(t.Context(), &by)
	if err != nil || aside.Files != 8 {
		t.Fatalf("set aside: %+v, %v", aside, err)
	}

	put(t, f, "v2/files/captures/new.json", `{}`, day+time.Hour)
	put(t, f, "v2/files/notes/half-copied.json", fits, time.Hour)
	if l := tidied(t, f, by, last); len(l.Moves) != 1 || l.Moves[0].Path != "v2/files/captures/new.json" || !l.Moves[0].Aside {
		t.Fatalf("one that changed since the last look: %+v", l.Moves)
	}
	if l := tidied(t, f, by, last); !l.AllFits(by) || len(l.Moves) != 0 {
		t.Fatalf("with nothing left that doesn't fit: %+v", l)
	}
}

func TestAFileWrittenAgainSinceTheLookIsLeftAlone(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	holding(t, f, by)
	put(t, f, "v2/files/captures/a.json", fits, 3*day)
	put(t, f, "v2/files/notes/b.json", `{}`, 3*day)
	l := looked(t, f, by, nil)
	if len(l.Moves) != 2 {
		t.Fatalf("%+v", l)
	}
	put(t, f, "v2/files/captures/a.json", fits, 0)
	put(t, f, "v2/files/notes/b.json", fits, 0)
	for _, m := range l.Moves {
		if err := f.MakeMove(m, 2); err != nil {
			t.Fatal(err)
		}
	}
	holds(t, f, "v2/dataset.yaml", "v2/files/captures/a.json", "v2/files/notes/b.json")
}

func TestNewRulesMoveNothingThatFitTheOnesBefore(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	holding(t, f, by)
	put(t, f, "v2/files/captures/old.json", fits, day)
	put(t, f, "v2/files/captures/never-fit.json", `{}`, day)
	stricter := parsed(t, strings.NewReplacer("[text]", "[text, mood]", "keep: 2d", "keep: 1h").Replace(captures))
	l := tidied(t, f, stricter, nil)
	if l.Unfit != 1 || !strings.Contains(l.Why, "captures/old.json") {
		t.Fatalf("%+v", l)
	}
	holds(t, f, "set-aside/v2/files/captures/never-fit.json", "v2/dataset.yaml", "v2/files/captures/old.json")
	put(t, f, "v2/dataset.yaml", "not: rules", 0)
	if l := looked(t, f, stricter, nil); l.Unfit != 1 || slices.ContainsFunc(l.Moves, func(m Move) bool { return strings.HasPrefix(m.Path, "v2/") }) {
		t.Fatalf("with the rules it was written by unknown: %+v", l)
	}
}

func TestAnEarlierVersionIsKeptByItsOwnRulesAndNotForever(t *testing.T) {
	was := parsed(t, strings.NewReplacer("version: 2", "version: 1", "captures/*.json", "screens/*.json").Replace(captures))
	by := parsed(t, captures)
	since := func(converted time.Duration) Folder {
		f := Folder(t.TempDir())
		holding(t, f, was)
		put(t, f, "v1/files/screens/due.json", fits, 3*day)
		put(t, f, "v1/files/screens/not-yet.json", fits, day)
		put(t, f, "v1/files/notes/a.json", fits, 900*day)
		c := &Conversion{in: f, from: 1, to: by, working: ".converting-1"}
		put(t, f, ".converting-1/dataset.yaml", captures, 0)
		_, err := c.copies(t.Context())
		if err == nil {
			err = c.TakeEffect()
		}
		at := time.Now().Add(-converted)
		if err := errors.Join(err, os.Chtimes(f.at("v1/converted.json"), at, at), os.RemoveAll(f.at("v2/files"))); err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := since(day)
	put(t, f, "set-aside/v1/files/screens/old.json", "{}", 3*day)
	tidied(t, f, by, nil)
	holds(t, f, "v1/converted.json", "v1/dataset.yaml", "v1/files/notes/a.json", "v1/files/screens/not-yet.json", "v2/dataset.yaml")
	put(t, f, "v1/files/notes/a.json", fits, day)
	tidied(t, f, by, nil)
	holds(t, f, "set-aside/v1/files/notes/a.json", "v1/converted.json", "v1/dataset.yaml", "v1/files/screens/not-yet.json", "v2/dataset.yaml")

	f = since(EarlierKept)
	tidied(t, f, by, tidied(t, f, by, nil))
	holds(t, f, "v2/dataset.yaml")
}

func TestWhatsSetAsideGoesOnceTheTimeOfItsKindIsOver(t *testing.T) {
	f, by := Folder(t.TempDir()), parsed(t, captures)
	holding(t, f, by)
	stays := []string{"set-aside/captures/no-version.json", "set-aside/v1/files/captures/unknown-rules.json", "set-aside/v2/files/captures/new.json", "set-aside/v2/files/notes/forever.json", "set-aside/v2/files/stray.txt"}
	for _, file := range stays {
		age := 900 * day
		if strings.HasSuffix(file, "new.json") {
			age = day
		}
		put(t, f, file, "{}", age)
	}
	for _, file := range []string{"set-aside/v2/files/captures/old.json", "set-aside/v2-2/files/captures/old.json"} {
		put(t, f, file, "{}", 3*day)
	}
	tidied(t, f, by, nil)
	holds(t, f, append(stays, "v2/dataset.yaml")...)
}

func TestAnEmptyDatasetTakesTheRulesOfAnyVersion(t *testing.T) {
	f, two := Folder(t.TempDir()), parsed(t, captures)
	one := parsed(t, strings.Replace(captures, "version: 2", "version: 1", 1))
	for _, by := range []Definition{one, two, one} {
		holding(t, f, by)
		if held, err := f.Held(); err != nil || !held.Empty || !held.Fits(by) {
			t.Fatalf("it holds %+v, %v", held, err)
		}
	}
	put(t, f, "v1/files/notes/a.json", fits, day)
	if err := f.WriteRules(two); err == nil {
		t.Fatal("it took the rules of another version over what it holds")
	}
	holds(t, f, "v1/dataset.yaml", "v1/files/notes/a.json")
}
