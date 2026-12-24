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
	l := existing.Only(app)
	matched := func(moved bool, want ...string) {
		t.Helper()
		if l.Match() == moved {
			t.Fatalf("before, that it matches is %t", !moved)
		}
		fills := map[string][]statustree.Node{"folder": {mail}, "mail": {&thing{key: "camera"}}}
		did := l.MakeMatch(func(n statustree.Node) {
			if n, ok := n.(*thing); ok {
				n.implies = fills[n.key]
			}
		})
		var are []string
		for _, n := range l.All() {
			are = append(are, n.Key())
		}
		if did != moved || !l.Match() || !slices.Equal(are, want) {
			t.Fatalf("moved %t, and there are %q, want %q", did, are, want)
		}
	}
	matched(false, "app")
	app.implies = []statustree.Node{folder}
	matched(true, "app", "camera", "folder", "mail")
	folder.implies, mail.implies = nil, append(mail.implies, mail)
	matched(false, "app", "camera", "folder", "mail")
	mail.implies = nil
	matched(true, "app", "folder")
	another := &other{thing{key: "folder"}}
	app.implies = []statustree.Node{another, folder}
	matched(true, "app", "folder")
	if l.At("folder") != statustree.Node(another) {
		t.Fatal("another kind by the same key replaces it, and the first answer wins")
	}
}
