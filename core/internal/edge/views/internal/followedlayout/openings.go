package followedlayout

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type openings struct {
	graph  string
	each   []string
	change string
}

const (
	allOf     = "all "
	theGroup  = "group "
	lastSteps = "last steps"
)

func (o openings) has(what string) bool { return slices.Contains(o.each, what) }

func (o openings) row() string {
	for _, each := range o.each {
		if thing, is := strings.CutPrefix(each, o.graph+" "); is {
			return thing
		}
	}
	return ""
}

func (o openings) ask(graph string, each []string) runstatus.FollowedAsked {
	return runstatus.FollowedAsked{Graph: graph, Open: each, Change: o.change}
}

func (o openings) turned(what string) runstatus.FollowedAsked {
	each := slices.DeleteFunc(slices.Clone(o.each), func(is string) bool { return is == what })
	if len(each) == len(o.each) {
		each = append(each, what)
	}
	return o.ask(o.graph, each)
}

func (o openings) turnedLastSteps() runstatus.FollowedAsked {
	o.each = o.rowIn(o.graph, "")
	return o.turned(lastSteps)
}

func (o openings) withRow(thing string) runstatus.FollowedAsked {
	each := o.rowIn(o.graph, thing)
	if thing != "" {
		each = slices.DeleteFunc(each, func(is string) bool { return is == lastSteps })
	}
	return o.ask(o.graph, each)
}

func (o openings) rowIn(graph, thing string) []string {
	each := slices.DeleteFunc(slices.Clone(o.each), func(is string) bool { return strings.HasPrefix(is, graph+" ") })
	if thing != "" {
		each = append(each, graph+" "+thing)
	}
	return each
}

func (o openings) to(graph string) runstatus.FollowedAsked { return o.ask(graph, o.each) }

func (o openings) toStatusOf(t *Thing) runstatus.FollowedAsked {
	each := o.rowIn(engine.EndStatus, t.Key)
	if group := theGroup + string(t.Group); (t.Group == Shared || t.Group == Internal) && !slices.Contains(each, group) {
		each = append(each, group)
	}
	return o.ask(engine.EndStatus, each)
}

func (o openings) seen(change string) runstatus.FollowedAsked {
	o.change = change
	return o.to(o.graph)
}
