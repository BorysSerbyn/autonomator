package views

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/looplayout"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

var elementKinds = map[runstatus.ElementKind]runstatus.GraphKind{
	runstatus.Sensor:     {Title: "Sensor", Icon: edge.IconEye},
	runstatus.Controller: {Title: "Controller", Icon: edge.IconSliders},
	runstatus.Actuator:   {Title: "Actuator", Icon: edge.IconHand},
}

var (
	youKind   = runstatus.GraphKind{Title: "You, told by the status", Icon: edge.IconPerson}
	arrowKind = runstatus.GraphKind{Title: "wakes what it points at, or crosses the outside's line", Icon: edge.IconArrow}
	madeKind  = runstatus.GraphKind{Title: "makes every other thing, so no arrow says it", Icon: edge.IconHome}
	loopsKey  = []runstatus.GraphKind{elementKinds[runstatus.Sensor], elementKinds[runstatus.Controller], elementKinds[runstatus.Actuator], youKind, arrowKind, madeKind}

	noActuatorNoVerdict = "no actuator, no verdict"
)

func drawLoops(s *runstatus.Status, h Hiding) {
	if len(s.Nodes) == 0 {
		return
	}
	groups, hiding := groupsBelowHead(s.Nodes), h.of(runstatus.DetailLoops)
	hidden := hiding.hidden(s.Nodes, groups)
	if s.Nodes[0].Key == headKey {
		groups[headKey], hidden[headKey] = internalGroup, hiding[internalGroup]
	}
	tended, inOne := map[string]legendGroup{}, inALoop(s.Nodes)
	for key, g := range groups {
		if inOne[key] {
			tended[key] = g
		}
	}
	shown := slices.DeleteFunc(slices.Clone(s.Nodes), func(n runstatus.Node) bool { return hidden[n.Key] })
	laid := looplayout.Draw(loopsOf(shown, s.Nodes, groups), "outside")
	laid.Key = loopsKey
	s.Graph = &runstatus.Graph{IconSize: looplayout.ThingSize, Width: laid.Width, Height: laid.Height, Views: graphViews, Legend: hiding.legend(tended), Loops: &laid.Loops}
	switch {
	case len(laid.Each) > 0:
	case len(tended) > 0:
		s.Graph.Nothing = "Every group is hidden."
	default:
		s.Graph.Nothing = "Nothing here is in a control loop."
	}
	for i, n := range s.Nodes {
		if at, ok := laid.At[n.Key]; ok {
			s.Nodes[i].Drawn = drawnNode(n, drawing{at: map[string]runstatus.Point{n.Key: at.Point}}, nil)
			s.Nodes[i].Drawn.Name = &at.Name
			s.Nodes[i].Drawn.Group = groups[n.Key].word
		}
	}
}

func inALoop(nodes []runstatus.Node) map[string]bool {
	in := map[string]bool{}
	for _, n := range nodes {
		for _, e := range n.TendedBy {
			in[n.Key] = true
			for _, by := range wokenBy(e.WokenBy) {
				in[by] = true
			}
		}
	}
	return in
}

func wokenBy(w runstatus.Waker) []string {
	if w.Thing == "" {
		return w.Answers
	}
	return append([]string{w.Thing}, w.Answers...)
}

func sensedInVain(nodes []runstatus.Node) map[string]bool {
	senses, heeded := map[string]bool{}, map[string]bool{}
	for _, n := range nodes {
		for _, e := range n.TendedBy {
			senses[n.Key] = senses[n.Key] || e.Kind == runstatus.Sensor
			heeded[n.Key] = heeded[n.Key] || e.Kind == runstatus.Actuator
			for _, by := range wokenBy(e.WokenBy) {
				heeded[by] = heeded[by] || by != n.Key
			}
		}
	}
	maps.DeleteFunc(senses, func(key string, isSensed bool) bool { return !isSensed || heeded[key] })
	return senses
}

func loopsOf(shown, all []runstatus.Node, groups map[string]legendGroup) []*looplayout.Loop {
	inOne, inVain := inALoop(shown), sensedInVain(all)
	var loops []*looplayout.Loop
	alike, tended, of := map[string][]runstatus.Node{}, []string{}, map[string]*looplayout.Loop{}
	for _, n := range inDrawnOrder(shown, groups) {
		if inOne[n.Key] {
			how := howTended(n, groups[n.Key])
			if alike[how] == nil {
				tended = append(tended, how)
			}
			alike[how] = append(alike[how], n)
		}
	}
	for _, how := range tended {
		l := &looplayout.Loop{Group: groups[alike[how][0].Key].word}
		for _, n := range alike[how] {
			l.Things = append(l.Things, looplayout.Thing{Key: n.Key, Name: cmp.Or(n.Name, drawnKind(n).Title)})
			of[n.Key] = l
		}
		loops = append(loops, l)
	}
	for i, l := range loops {
		things := alike[tended[i]]
		for j, e := range things[0].TendedBy {
			var wakers []runstatus.Waker
			for _, n := range things {
				wakers = append(wakers, n.TendedBy[j].WokenBy)
			}
			into := map[runstatus.ElementKind]*[]*looplayout.Element{runstatus.Sensor: &l.Sensors, runstatus.Controller: &l.Controllers, runstatus.Actuator: &l.Actuators}[e.Kind]
			*into = append(*into, element(e, wakers, things[0].Key, l, of))
		}
		for _, es := range [][]*looplayout.Element{l.Sensors, l.Controllers, l.Actuators} {
			slices.SortStableFunc(es, func(a, b *looplayout.Element) int { return cmp.Compare(len(b.WokenFrom), len(a.WokenFrom)) })
		}
		switch {
		case things[0].JudgesItself:
			l.You = &runstatus.Drawn{Key: "you, of " + things[0].Key, GraphKind: youKind, Label: youKind.Title, Summary: "What's wrong is in the status, for you to fix"}
		case inVain[things[0].Key]:
			l.WhyOpen = noActuatorNoVerdict
		}
	}
	return loops
}

func element(e runstatus.Element, wakers []runstatus.Waker, on string, in *looplayout.Loop, of map[string]*looplayout.Loop) *looplayout.Element {
	kind, by, byItself := elementKinds[e.Kind], wakers[0], e.WokenBy.Thing == on
	alike := !slices.ContainsFunc(wakers, func(w runstatus.Waker) bool { return !reflect.DeepEqual(w, by) })
	drawn := &looplayout.Element{Drawn: runstatus.Drawn{Key: e.Name, GraphKind: kind, Label: kind.Title + " · " + e.Short}, Does: e.Short, ByItself: byItself}
	how := "Woken when "
	switch {
	case byItself:
		drawn.When = "it changes"
	case by.Answers != nil:
		drawn.When, drawn.Icon = "what follows from another thing changes", edge.IconArrow
	case by.File != "":
		drawn.When, drawn.Icon = "its file is taken in", edge.IconArrow
		if by.File != on {
			drawn.When = "the file of " + thingText(by.File, alike) + " is taken in"
		}
	case by.Schedule != "":
		drawn.When, drawn.Icon, how = words.Uncapitalize(schedule.Text(by.Schedule)), edge.IconClock, "Woken "
	case by.Stream != "":
		drawn.When, drawn.Icon, how = "its own stream", edge.IconWave, "Woken by "
		if alike {
			drawn.When = by.Stream
		}
	default:
		drawn.When, drawn.Icon = thingText(by.Thing, alike)+" changes", edge.IconArrow
	}
	drawn.Drawn.Summary = how + drawn.When
	for _, w := range wakers {
		for _, key := range wokenBy(w) {
			if from := of[key]; !byItself && from != nil && from != in && !slices.Contains(drawn.WokenFrom, from) {
				drawn.WokenFrom = append(drawn.WokenFrom, from)
			}
		}
	}
	return drawn
}

func thingText(key string, theSame bool) string {
	_, name, kinded := strings.Cut(key, ":")
	kind := words.Uncapitalize(kindOf(key).Title)
	switch {
	case !kinded:
		return "the " + key
	case theSame:
		return "the " + kind + " " + name
	}
	return "its " + kind
}

func inDrawnOrder(nodes []runstatus.Node, groups map[string]legendGroup) []runstatus.Node {
	order := []legendGroup{{}, internalGroup, automationGroup, externalGroup, remoteGroup}
	return slices.SortedStableFunc(slices.Values(nodes), func(a, b runstatus.Node) int {
		return cmp.Compare(slices.Index(order, groups[a.Key]), slices.Index(order, groups[b.Key]))
	})
}

func howTended(n runstatus.Node, g legendGroup) string {
	if len(n.TendedBy) == 0 {
		return n.Key
	}
	how := []string{g.word, fmt.Sprint(n.JudgesItself)}
	for _, e := range n.TendedBy {
		by := e.WokenBy.Schedule
		switch {
		case e.WokenBy.Thing == n.Key:
			by = "itself"
		case e.WokenBy.Thing != "":
			by = "another"
		case e.WokenBy.File == n.Key:
			by = "its file"
		}
		how = append(how, string(e.Kind), e.Short, by)
	}
	return strings.Join(how, "\n")
}
