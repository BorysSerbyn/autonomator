package existing_test

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/existing"
)

type thing struct{ key string }

func (t *thing) Key() string { return t.key }

func TestWhatExistsSaysWhichThingsCameWentOrWereReplaced(t *testing.T) {
	app, mail, camera, another := &thing{key: "app"}, &thing{key: "mail"}, &thing{key: "camera"}, &thing{key: "mail"}
	l := existing.Only(app)
	var moved []string
	l.Tells(func(each []string) { moved = each })
	becomes := func(want []string, is ...*thing) {
		t.Helper()
		byKey := map[string]*thing{}
		for _, n := range is {
			byKey[n.key] = n
		}
		moved = nil
		if changed := l.Becomes(byKey); !slices.Equal(moved, want) || changed != (len(want) > 0) {
			t.Fatalf("changed %v, moved %q, want %q", changed, moved, want)
		}
		if len(l.All()) != len(is) || slices.ContainsFunc(is, func(n *thing) bool { return l.At(n.key) != n }) {
			t.Fatalf("there are %v", l.All())
		}
	}
	becomes([]string{"camera", "mail"}, app, mail, camera)
	becomes(nil, app, mail, camera)
	becomes([]string{"mail", "camera"}, app, another)
}
