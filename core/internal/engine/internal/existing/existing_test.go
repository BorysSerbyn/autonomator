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

func keys(ns []statustree.Node) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Key()
	}
	return out
}

func TestWhatExistsIsWhatFollowsFromTheAppAndFromWhatHoldsItself(t *testing.T) {
	var l existing.List
	app, folder, mail := &thing{key: "app"}, &thing{key: "folder"}, &thing{key: "mail"}
	app.implies = []statustree.Node{folder}
	fills := map[string][]statustree.Node{"folder": {mail}, "mail": {&thing{key: "camera"}}}
	match := func() (made, dropped []string) {
		m, d := l.Match(app, func(n statustree.Node) {
			if x, ok := n.(*thing); ok && fills[x.key] != nil {
				x.implies = fills[x.key]
			}
		})
		return keys(m), keys(d)
	}
	if made, _ := match(); !slices.Equal(made, []string{"folder", "mail", "camera"}) || !l.Matches(app) {
		t.Fatalf("one match follows what's new until nothing is: %q", made)
	}
	is := l.At("mail")
	folder.implies, mail.implies = nil, append(mail.implies, mail)
	if made, dropped := match(); len(made)+len(dropped) != 0 || l.At("mail") != is {
		t.Fatalf("what answers with itself stays, and what it implies: made %q, dropped %q", made, dropped)
	}
	mail.implies = nil
	if l.Matches(app) {
		t.Fatal("it holds nothing of its own anymore")
	}
	if _, dropped := match(); !slices.Equal(dropped, []string{"camera", "mail"}) {
		t.Fatalf("dropped %q", dropped)
	}
	replaced := &other{thing{key: "folder"}}
	app.implies = []statustree.Node{replaced, folder}
	if made, dropped := match(); !slices.Equal(made, []string{"folder"}) || !slices.Equal(dropped, []string{"folder"}) || l.At("folder") != statustree.Node(replaced) {
		t.Fatalf("another kind by the same key replaces it, and the first answer wins: made %q, dropped %q", made, dropped)
	}
}
