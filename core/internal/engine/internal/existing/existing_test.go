package existing_test

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type thing struct {
	statustree.Node
	key string
}

func (t *thing) Key() string { return t.key }

func TestWhatExistsSaysWhichThingsCameWentOrWereReplaced(t *testing.T) {
	app, mail, camera, another := &thing{key: "app"}, &thing{key: "mail"}, &thing{key: "camera"}, &thing{key: "mail"}
	l := existing.Only(app)
	becomes := func(moved []string, is ...*thing) {
		t.Helper()
		byKey := map[string]statustree.Node{}
		for _, n := range is {
			byKey[n.key] = n
		}
		if got := l.Becomes(byKey); !slices.Equal(got, moved) {
			t.Fatalf("moved %q, want %q", got, moved)
		}
		if len(l.All()) != len(is) || slices.ContainsFunc(is, func(n *thing) bool { return l.At(n.key) != statustree.Node(n) }) {
			t.Fatalf("there are %v", l.All())
		}
	}
	becomes([]string{"camera", "mail"}, app, mail, camera)
	becomes(nil, app, mail, camera)
	becomes([]string{"mail", "camera"}, app, another)
}
