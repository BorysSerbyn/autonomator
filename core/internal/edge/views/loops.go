package views

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/looplayout"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

var markKinds = map[runstatus.ElementKind]runstatus.GraphKind{
	runstatus.Sensor:     {Title: "Sensor", Icon: edge.IconEye},
	runstatus.Controller: {Title: "Controller", Icon: edge.IconSliders},
	runstatus.Actuator:   {Title: "Actuator", Icon: edge.IconHand},
}

var (
	youKind   = runstatus.GraphKind{Title: "You, told by the status", Icon: edge.IconPerson}
	arrowKind = runstatus.GraphKind{Title: "wakes or tells what it points at, or crosses the outside's line", Icon: edge.IconArrow}
	loopsKey  = []runstatus.GraphKind{markKinds[runstatus.Sensor], markKinds[runstatus.Controller], markKinds[runstatus.Actuator], youKind, arrowKind}

	whyOpen = []string{"no actuator,", "no verdict"}
)

func drawLoops(s *runstatus.Status, nodes []runstatus.Node, h Hiding) {
	if len(nodes) == 0 {
		return
	}
	groups, hiding := groupsBelowHead(nodes), h.of(runstatus.DetailLoops)
	hidden := hiding.hidden(nodes, groups)
	tended, inOne := map[string]legendGroup{}, inALoop(nodes)
	for key, g := range groups {
		if inOne[key] {
			tended[key] = g
		}
	}
	shown := slices.DeleteFunc(slices.Clone(nodes), func(n runstatus.Node) bool { return hidden[n.Key] })
	drawing := looplayout.Draw(loopsOf(shown, nodes, groups), "outside")
	drawing.Key = loopsKey
	s.Graph = &runstatus.Graph{IconSize: looplayout.ThingSize, Width: drawing.Width, Height: drawing.Height, Legend: hiding.legend(tended), Loops: &drawing.Loops}
	for i, n := range s.Nodes {
		if at, ok := drawing.At[n.Key]; ok {
			s.Nodes[i].Drawn = drawnThing(n, at)
			s.Nodes[i].Drawn.Group = groups[n.Key].word
		}
	}
}

func inALoop(nodes []runstatus.Node) map[string]bool {
	in := map[string]bool{}
	for _, n := range nodes {
		for _, e := range n.TendedBy {
			in[n.Key] = true
			in[e.WokenBy.Thing] = true
			for _, other := range e.Writes {
				in[other] = true
			}
		}
	}
	return in
}

func sensed(nodes []runstatus.Node) map[string]bool {
	by := map[string]bool{}
	for _, n := range nodes {
		for _, e := range n.TendedBy {
			if e.Kind != runstatus.Sensor {
				continue
			}
			by[n.Key] = by[n.Key] || len(e.Writes) == 0
			for _, other := range e.Writes {
				by[other] = true
			}
		}
	}
	return by
}

func loopsOf(shown, all []runstatus.Node, groups map[string]legendGroup) []*looplayout.Loop {
	inOne, isSensed, named := inALoop(shown), sensed(all), byKey(all)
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
		l := &looplayout.Loop{}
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
			*into = append(*into, element(e, wakers, e.WokenBy.Thing == things[0].Key, l, of, named))
			for _, key := range e.Writes {
				if to := of[key]; to != nil && to != l && !slices.Contains(l.Tells, to) {
					l.Tells = append(l.Tells, to)
				}
			}
		}
		for _, es := range [][]*looplayout.Element{l.Sensors, l.Controllers, l.Actuators} {
			slices.SortStableFunc(es, func(a, b *looplayout.Element) int { return cmp.Compare(len(b.WokenFrom), len(a.WokenFrom)) })
		}
		switch {
		case things[0].JudgesItself:
			l.You = &runstatus.Mark{GraphKind: youKind, Label: youKind.Title, Summary: "What's wrong is in the status, for you to fix"}
		case isSensed[things[0].Key] && len(l.Actuators) == 0:
			l.WhyOpen = whyOpen
		}
	}
	return loops
}

func element(e runstatus.Element, wakers []runstatus.Waker, byItself bool, on *looplayout.Loop, of map[string]*looplayout.Loop, named map[string]runstatus.Node) *looplayout.Element {
	kind := markKinds[e.Kind]
	drawn := &looplayout.Element{Mark: runstatus.Mark{GraphKind: kind, Label: kind.Title + " · " + e.Short}, Does: e.Short, ByItself: byItself}
	by, alike := wakers[0], len(slices.Compact(slices.Clone(wakers))) == 1
	how := "Woken when "
	switch {
	case byItself:
		drawn.When = "it changes"
	case by.Schedule != "":
		drawn.When, drawn.Icon, how = everyText(by.Schedule), edge.IconClock, "Woken "
	case by.Stream != "":
		drawn.When, drawn.Icon, how = "its own stream", edge.IconWave, "Woken by "
		if alike {
			drawn.When = by.Stream
		}
	default:
		drawn.When, drawn.Icon = "its "+words.Uncapitalize(kindOf(by.Thing).Title)+" changes", edge.IconArrow
		if alike {
			drawn.When = cmp.Or(named[by.Thing].Name, by.Thing) + " changes"
		}
	}
	drawn.Mark.Summary = how + drawn.When
	for _, w := range wakers {
		if from := of[w.Thing]; !byItself && from != nil && from != on && !slices.Contains(drawn.WokenFrom, from) {
			drawn.WokenFrom = append(drawn.WokenFrom, from)
		}
	}
	return drawn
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
		switch e.WokenBy.Thing {
		case "":
		case n.Key:
			by = "itself"
		default:
			by = "another"
		}
		how = append(how, string(e.Kind), e.Short, by)
	}
	return strings.Join(how, "\n")
}

func everyText(expr string) string {
	every, isEvery := strings.CutPrefix(expr, "@every ")
	d, err := time.ParseDuration(every)
	if !isEvery || err != nil {
		return schedule.Text(expr)
	}
	for _, unit := range []struct {
		of   time.Duration
		name string
	}{{time.Hour, "h"}, {time.Minute, "min"}, {time.Second, "s"}} {
		if d >= unit.of && d%unit.of == 0 {
			return fmt.Sprintf("every %d %s", d/unit.of, unit.name)
		}
	}
	return "every " + every
}

func drawnThing(n runstatus.Node, at runstatus.Point) *runstatus.Drawn {
	return drawnNode(n, drawing{at: map[string]runstatus.Point{n.Key: at}}, nil)
}
