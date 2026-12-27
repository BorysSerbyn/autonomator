package desired_test

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
)

type said = map[string]desired.Says

func implies(names ...string) desired.Says { return desired.Says{Implies: names} }

func named(g desired.Graph) (names []string) {
	for name := range g.All() {
		names = append(names, name)
	}
	return names
}

func TestWhatShouldExistIsWhatFollowsFromTheAppAndFromWhatHoldsItself(t *testing.T) {
	g := desired.Only("app")
	for _, step := range []struct {
		said  said
		says  string
		names []string
	}{
		{said{"app": implies("folder")}, "added folder (app)", []string{"app", "folder"}},
		{said{"folder": implies("mail")}, "added mail (folder)", []string{"app", "folder", "mail"}},
		{said{"mail": implies("camera")}, "added camera (mail)", []string{"app", "camera", "folder", "mail"}},
		{said{"folder": implies(), "mail": implies("camera", "mail")}, "", []string{"app", "camera", "folder", "mail"}},
		{said{"mail": implies("camera")}, "dropped camera (mail), mail (mail)", []string{"app", "folder"}},
	} {
		is := g.OnceTheySay(step.said)
		if says := is.Since(g); says != step.says || !slices.Equal(named(is), step.names) {
			t.Fatalf("once they say %v there should be %q, and it says %q", step.said, named(is), says)
		}
		g = is
	}
}

func TestAThingTheAppAloneSaysIsTheAppsUntilAnotherSaysItToo(t *testing.T) {
	g := desired.Only("app").OnceTheySay(said{"app": implies("events", "folder")})
	if !g.SaidByTheAppAlone("events") {
		t.Fatal("nothing else says it")
	}
	if g = g.OnceTheySay(said{"folder": implies("events")}); g.SaidByTheAppAlone("events") {
		t.Fatal("the folder says it too")
	}
	if g = g.OnceTheySay(said{"folder": implies(), "events": implies("events")}); !g.SaidByTheAppAlone("events") {
		t.Fatal("that it holds itself makes it no other thing")
	}
}

func TestManyThingsAtOnceAreSaidInOneShortLine(t *testing.T) {
	g := desired.Only("app")
	if says := g.OnceTheySay(said{"app": implies("a", "b", "c", "d", "e", "f", "g")}).Since(g); says != "added a (app), b (app), c (app), d (app), e (app), 2 more" {
		t.Fatalf("it says %q", says)
	}
}
