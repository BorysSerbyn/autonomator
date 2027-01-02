package archive_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
)

type note struct {
	ID   string    `json:"id"`
	At   time.Time `json:"at"`
	Open bool      `json:"open"`
}

func (n note) Filed() (string, time.Time) { return n.ID, n.At }
func (n note) FiledAs(id string) note     { n.ID = id; return n }

func ids(notes []note) []string {
	var out []string
	for _, n := range notes {
		out = append(out, n.ID)
	}
	return out
}

func TestAnArchiveKeepsWhatItsRuleSaysAndTheDiskKeepsTheRest(t *testing.T) {
	dir := t.TempDir()
	keep := archive.Keep[note]{Newest: 1, While: func(n note) bool { return n.Open }}
	a, err := archive.Open(dir, keep)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	first, _ := a.Append(note{At: at, Open: true})
	second, _ := a.Append(note{At: at})
	third, _ := a.Append(note{At: at.Add(time.Hour)})
	if first.ID == second.ID || len(a.Kept()) != 2 || a.Kept()[0].ID != first.ID || a.Kept()[1].ID != third.ID {
		t.Fatalf("kept %v of %s %s %s", ids(a.Kept()), first.ID, second.ID, third.ID)
	}
	first.Open = false
	if err := a.Change(first); err != nil {
		t.Fatal(err)
	}
	if got, err := a.Get(second.ID); err != nil || got != second {
		t.Fatalf("an entry it no longer keeps, from the disk: %+v %v", got, err)
	}
	if err := a.Change(note{ID: "2026-01-01T000000Z", At: at}); err == nil {
		t.Fatal("changed an entry it never had")
	}
	reopened, err := archive.Open(dir, keep)
	if err != nil || len(reopened.Kept()) != 1 || reopened.Kept()[0] != third {
		t.Fatalf("reopened, it keeps %v: %v", ids(reopened.Kept()), err)
	}
	if err := reopened.Drop(third.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if listed, _ := reopened.Listed(); len(listed) != 1 || listed[0].ID != first.ID || len(reopened.Kept()) != 0 {
		t.Fatalf("after a drop: %v, kept %v", listed, ids(reopened.Kept()))
	}
}

func TestAnEntryMovedLaterIsStillTheNewestAfterReopening(t *testing.T) {
	dir := t.TempDir()
	keep := archive.Keep[note]{Newest: 2}
	a, _ := archive.Open(dir, keep)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	first, _ := a.Append(note{At: at})
	if _, err := a.Append(note{At: at.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	first.At = at.Add(time.Hour)
	if err := a.Change(first); err != nil {
		t.Fatal(err)
	}
	reopened, err := archive.Open(dir, keep)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ids(reopened.Kept()), ids(a.Kept()); len(got) != 2 || got[0] != want[0] || got[1] != first.ID {
		t.Fatalf("reopened, it keeps %v in that order; before, %v", got, want)
	}
}

func TestAnEntryKeptUntilItsClosedOutlastsNewerOnes(t *testing.T) {
	a := archive.InMemory(archive.Keep[note]{Newest: 1, Until: func(n note) bool { return !n.Open }})
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	open, _ := a.Append(note{At: at, Open: true})
	later, _ := a.Append(note{At: at.Add(time.Hour)})
	if got := ids(a.Kept()); len(got) != 2 || got[0] != open.ID {
		t.Fatalf("while it's open, it keeps %v", got)
	}
	open.Open = false
	if err := a.Change(open); err != nil || len(a.Kept()) != 1 || a.Kept()[0] != later {
		t.Fatalf("once it's closed, it keeps %v: %v", ids(a.Kept()), err)
	}
}

func TestAFolderItCantWriteFailsAnAppendRatherThanHangingIt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	a, _ := archive.Open(file, archive.Keep[note]{Newest: 1})
	done := make(chan error)
	go func() {
		_, err := a.Append(note{At: time.Now()})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("filed into a folder that's a file")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still appending after 5s")
	}
}

func TestAnEntryNamedByAnEarlierVersionIsRefiledUnderItsNameAndNothingIsFiledOverIt(t *testing.T) {
	dir := t.TempDir()
	keep := archive.Keep[note]{Newest: 2}
	a, _ := archive.Open(dir, keep)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	former := note{ID: "20261120T090000-0123456789abcdef", At: at}
	if err := a.Refile(former); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []note{{ID: former.ID, At: at, Open: true}, {ID: "20261120T090000-/../x", At: at}, {At: at}} {
		if err := a.Refile(bad); err == nil {
			t.Fatalf("refiled %+v", bad)
		}
	}
	later, _ := a.Append(note{ID: former.ID, At: at.Add(time.Minute)})
	reopened, err := archive.Open(dir, keep)
	if got := ids(reopened.Kept()); err != nil || len(got) != 2 || got[0] != former.ID || got[1] != later.ID || later.ID == former.ID || reopened.Kept()[0].Open {
		t.Fatalf("reopened, it keeps %v: %v", got, err)
	}
}

func TestWhatWasFiledSinceATimeIsAllFoundHoweverLittleIsKeptAndSaysWhatItCantRead(t *testing.T) {
	dir, now := t.TempDir(), time.Now().UTC().Truncate(time.Second)
	a, err := archive.Open(dir, archive.Keep[note]{Newest: 1, Within: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for _, ago := range []time.Duration{4 * time.Hour, 3 * time.Hour, 30 * time.Minute, 10 * time.Minute} {
		if _, err := a.Append(note{At: now.Add(-ago)}); err != nil {
			t.Fatal(err)
		}
	}
	sinceIn := func(a *archive.Archive[note], ago time.Duration) (since []note, err error) {
		err = a.Since(now.Add(-ago), func(n *note) { since = append(since, *n) })
		return since, err
	}
	for ago, want := range map[time.Duration]int{20 * time.Minute: 1, 30 * time.Minute: 2, 3 * time.Hour: 3, 9 * time.Hour: 4} {
		if since, err := sinceIn(a, ago); err != nil || len(since) != want {
			t.Errorf("since %v ago: %v %v, want %d", ago, ids(since), err, want)
		}
	}
	newest := a.Kept()[len(a.Kept())-1]
	if err := os.WriteFile(filepath.Join(dir, newest.ID+".json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := archive.Open(dir, archive.Keep[note]{Newest: 1, Within: time.Hour})
	if err == nil {
		t.Fatal("a damaged entry goes unsaid")
	}
	if since, err := sinceIn(reopened, 30*time.Minute); err == nil || len(since) != 1 {
		t.Errorf("with one it can't read: %v %v", ids(since), err)
	}
	if err := reopened.Drop(newest.ID); err != nil {
		t.Fatal(err)
	}
	if since, err := sinceIn(reopened, 30*time.Minute); err != nil || len(since) != 1 {
		t.Errorf("once that's gone: %v %v", ids(since), err)
	}
}

func TestWhatItLetGoOfIsReadFromTheDiskThoughTheClockIsSetBack(t *testing.T) {
	a, err := archive.Open(t.TempDir(), archive.Keep[note]{Newest: 1, Within: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	halfAnHourAgo := time.Now().Add(-30 * time.Minute)
	filed, _ := a.Append(note{At: time.Now().Add(-90 * time.Minute)})
	if _, err := a.Append(note{At: time.Now()}); err != nil || len(a.Kept()) != 1 {
		t.Fatalf("it keeps %v: %v", ids(a.Kept()), err)
	}
	var read []note
	for _, since := range []time.Time{filed.At, halfAnHourAgo} {
		if err := a.Since(since, func(n *note) { read = append(read, *n) }); err != nil {
			t.Fatal(err)
		}
	}
	if len(read) != 3 {
		t.Fatalf("read %v", ids(read))
	}
}

func TestEntriesFiledInTheSameSecondAreNamedInOrderWithoutTryingEachNameTaken(t *testing.T) {
	a := archive.InMemory(archive.Keep[note]{Newest: 5000})
	began, at := time.Now(), time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for range 3000 {
		if _, err := a.Append(note{At: at}); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("filing 3000 entries took %s", took)
	}
	last := a.Kept()[2999]
	if at, err := archive.Stamped(last.ID); err != nil || at.Nanosecond() != 2999 {
		t.Errorf("the last is named %s: %v", last.ID, err)
	}
}
