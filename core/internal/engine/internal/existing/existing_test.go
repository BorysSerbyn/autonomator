package existing_test

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type thing struct {
	statustree.Node
	key     string
	implies []statustree.Node
}

func (t *thing) Key() string                { return t.key }
func (t *thing) Implies() []statustree.Node { return t.implies }

type other struct{ thing }

func TestWhatExistsIsWhatFollowsFromTheAppAndFromWhatHoldsItself(t *testing.T) {
	app, folder, mail := &thing{key: "app"}, &thing{key: "folder"}, &thing{key: "mail"}
	did := false
	l := existing.Only(app, func(string) { did = true })
	matched := func(asBefore, moved bool, says string, want ...string) {
		t.Helper()
		if l.Match() != asBefore {
			t.Fatalf("before, that it matches is %t", !asBefore)
		}
		fills := map[string][]statustree.Node{"folder": {mail}, "mail": {&thing{key: "camera"}}}
		did = false
		changed := l.MakeMatch(func(n statustree.Node) {
			if n, ok := n.(*thing); ok {
				n.implies = fills[n.key]
			}
		})
		var are []string
		for _, n := range l.All() {
			are = append(are, n.Key())
		}
		if changed != says {
			t.Fatalf("it says %q, want %q", changed, says)
		}
		if did != moved || !l.Match() || !slices.Equal(are, want) {
			t.Fatalf("moved %t, and there are %q, want %q", did, are, want)
		}
	}
	matched(true, false, "", "app")
	app.implies = []statustree.Node{folder}
	matched(false, true, "added camera (mail), folder (app), mail (folder)", "app", "camera", "folder", "mail")
	folder.implies, mail.implies = nil, append(mail.implies, mail)
	matched(false, false, "", "app", "camera", "folder", "mail")
	mail.implies = nil
	matched(false, true, "dropped camera (mail), mail (mail)", "app", "folder")
	another := &other{thing{key: "folder"}}
	app.implies = []statustree.Node{another, folder}
	matched(false, true, "", "app", "folder")
	if l.At("folder") != statustree.Node(another) {
		t.Fatal("another kind by the same key replaces it, and the first answer wins")
	}
}

func TestManyThingsAtOnceAreSaidInOneShortLine(t *testing.T) {
	app := &thing{key: "app"}
	l := existing.Only(app, func(string) {})
	for _, key := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		app.implies = append(app.implies, &thing{key: key})
	}
	if !l.AnswersAnew(app) {
		t.Fatal("its answer changed and that isn't noticed")
	}
	if changed := l.MakeMatch(func(statustree.Node) {}); changed != "added a (app), b (app), c (app), d (app), e (app), 2 more" {
		t.Fatalf("it says %q", changed)
	}
	if l.AnswersAnew(app) {
		t.Fatal("the same answer is taken for a new one")
	}
}
