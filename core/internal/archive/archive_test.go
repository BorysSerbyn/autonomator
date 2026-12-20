package archive_test

import (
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
