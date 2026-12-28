package desired

import (
	"cmp"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
)

type Line struct {
	To  string
	Off bool
}

type Says struct {
	Implies     []string
	Lines       []Line
	BelowTheApp []Placed
}

type Placed struct {
	Place int
	Name  string
}

func (s Says) Needing(lines ...Line) Says {
	for _, l := range lines {
		s.Implies, s.Lines = append(s.Implies, l.To), append(s.Lines, l)
	}
	return s
}

func (s Says) Hearing(name string) Says {
	s.Lines = append(s.Lines, Line{To: name})
	return s
}

func (s Says) RightBelowTheApp(place int, name string) Says {
	s.BelowTheApp = append(s.BelowTheApp, Placed{place, name})
	return s
}

func (s Says) Same(as Says) bool {
	return slices.Equal(s.Implies, as.Implies) && slices.Equal(s.Lines, as.Lines) && slices.Equal(s.BelowTheApp, as.BelowTheApp)
}

type Thing struct {
	Says
	By string
}

type Graph struct {
	app    string
	things map[string]Thing
}

func Only(app string) Graph { return Graph{app, map[string]Thing{app: {By: app}}} }

func (g Graph) Of(name string) (is Thing, should bool) {
	is, should = g.things[name]
	return is, should
}

func (g Graph) All() iter.Seq2[string, Thing] {
	return func(yield func(string, Thing) bool) {
		for _, name := range slices.Sorted(maps.Keys(g.things)) {
			if !yield(name, g.things[name]) {
				return
			}
		}
	}
}

func (g Graph) BelowTheApp() []string {
	var all []Placed
	for _, is := range g.things {
		all = append(all, is.BelowTheApp...)
	}
	slices.SortFunc(all, func(a, b Placed) int { return cmp.Or(cmp.Compare(a.Place, b.Place), cmp.Compare(a.Name, b.Name)) })
	names := make([]string, len(all))
	for i, is := range all {
		names[i] = is.Name
	}
	return slices.Compact(names)
}

func (g Graph) SaidByTheAppAlone(name string) bool { return g.things[name].By == g.app }

func (g Graph) OnceTheySay(said map[string]Says) Graph {
	is := Only(g.app)
	says := func(name string) Says {
		if now, asked := said[name]; asked {
			return now
		}
		return g.things[name].Says
	}
	var follow func(name, by string)
	follow = func(name, by string) {
		if was, there := is.things[name]; there {
			if was.By == g.app && by != name && name != g.app {
				is.things[name] = Thing{was.Says, by}
			}
			return
		}
		is.things[name] = Thing{says(name), by}
		for _, implied := range is.things[name].Implies {
			follow(implied, name)
		}
	}
	is.things[g.app] = Thing{says(g.app), g.app}
	for _, implied := range is.things[g.app].Implies {
		follow(implied, g.app)
	}
	for _, name := range slices.Sorted(maps.Keys(said)) {
		if slices.Contains(said[name].Implies, name) {
			follow(name, name)
		}
	}
	return is
}

const mostSaid = 5

func (g Graph) Since(was Graph) string {
	var parts []string
	for _, went := range []struct {
		how  string
		what []string
	}{{"added", g.without(was)}, {"dropped", was.without(g)}} {
		each := went.what[:min(mostSaid, len(went.what))]
		if more := len(went.what) - len(each); more > 0 {
			each = append(slices.Clone(each), strconv.Itoa(more)+" more")
		}
		if len(each) > 0 {
			parts = append(parts, went.how+" "+strings.Join(each, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

func (g Graph) without(other Graph) (only []string) {
	for name, is := range g.All() {
		if _, there := other.things[name]; !there {
			if is.By != name {
				name += " (" + is.By + ")"
			}
			only = append(only, name)
		}
	}
	return only
}
