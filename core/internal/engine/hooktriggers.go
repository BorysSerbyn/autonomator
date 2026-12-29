package engine

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type input interface {
	fromOutside | fromStateChange | fromInput | fromOutput
	hears(hook string, ev occurrence.Observed) bool
	inForce() bool
	shownAs(by *runstatus.Waker)
	wants() wanted
	only() evaluating.Input[bool]
	listensTo() evaluating.Heard
}

type fromOutside struct {
	Stream string
	Event  string
	For    string
	gate
	noOutput
	brings func(ev occurrence.Observed) bool
}

type fromStateChange struct {
	part string
	of   string
	gate
	noOutput
	brings func(part string) bool
}

type gate struct{ while evaluating.Input[bool] }

func (g gate) inForce() bool { return g.while == nil || evaluating.Now(g.while) }

func (g gate) only() evaluating.Input[bool] {
	if g.while == nil {
		return evaluating.Fixed(true)
	}
	return g.while
}

func (t fromOutside) bringing(brings func(ev occurrence.Observed) bool) fromOutside {
	t.brings = brings
	return t
}

func (t fromStateChange) bringing(brings func(part string) bool) fromStateChange {
	t.brings = brings
	return t
}

func anyThing(brings func(part string) bool) fromStateChange {
	return fromStateChange{part: anyPart, brings: brings}
}

func (t fromOutside) wants() wanted     { return wanted{stream: t.Stream, event: t.Event} }
func (t fromStateChange) wants() wanted { return wanted{stream: string(stateChanges), part: t.part} }

type stateStream string

const (
	theClock                   = "the clock"
	stateChanges   stateStream = "state changes"
	justSubscribed             = "just subscribed"
)

func changed(part string) occurrence.Observed {
	return occurrence.Observed{ID: part, Type: part, Stream: string(stateChanges)}
}

func onStream(stream string) fromOutside { return fromOutside{Stream: stream} }

func every(d time.Duration) fromOutside {
	return fromOutside{Stream: theClock, Event: "@every " + d.String()}
}

func changeTo(n statustree.Node) fromStateChange {
	return fromStateChange{part: n.Key(), of: n.Key()}
}

func changeToIts(n statustree.Node, value string) fromStateChange {
	return fromStateChange{part: partOf(n.Key(), value), of: n.Key()}
}

func (t fromOutside) onlyWhile(on evaluating.Input[bool]) fromOutside {
	t.while = on
	return t
}

func (t fromStateChange) onlyWhile(on evaluating.Input[bool]) fromStateChange {
	t.while = on
	return t
}

func (t fromOutside) hears(hook string, ev occurrence.Observed) bool {
	if t.brings != nil && !t.brings(ev) {
		return false
	}
	if tick, ticked := occurrence.TickOf(ev); ticked && t.Stream == theClock && t.Event != "" {
		_, came := occurrence.Schedule(t.Event).Within(hook, tick)
		return came
	}
	return ev.Reaches(cmp.Or(t.For, hook)) && (automations.On{Stream: t.Stream, Type: t.Event}).Matches(ev.Type)
}

func (t fromStateChange) hears(_ string, ev occurrence.Observed) bool {
	return t.brings == nil || ev.Type == justSubscribed || t.brings(ev.Type)
}

func (t fromOutside) shownAs(by *runstatus.Waker) {
	if t.Stream == theClock {
		by.Schedule = t.Event
	} else {
		by.Stream = t.Stream
	}
}

func (t fromStateChange) shownAs(by *runstatus.Waker) { by.Thing = cmp.Or(t.of, by.Thing) }

type trigger struct {
	wanted
	hook  Hook
	hears func(ev occurrence.Observed) bool
}

type wanted struct{ stream, part, event string }

func (t *trigger) is(as *trigger) bool { return t.hook == as.hook && t.wanted == as.wanted }

func (t *trigger) given(ev occurrence.Observed) (j dispatch.Job, wanted bool) {
	if !t.hears(ev) {
		return j, false
	}
	return t.hook.comesDue(ev)
}

func given(ts []*trigger, ev occurrence.Observed) (jobs []dispatch.Job) {
	for _, t := range ts {
		if j, wanted := t.given(ev); wanted {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

const anyPart = ""

type subscribers struct {
	of map[statustree.Node][]*trigger
	to map[string][]*trigger
}

type subscribedTo struct {
	list   ownValue[subscribers]
	keeper Hook
}

func (s *subscribedTo) hearing(part string) []*trigger {
	if l := s.list.Load(); l != nil {
		return l.to[part]
	}
	return nil
}

func (s *subscribedTo) triggersOf(n statustree.Node) []*trigger {
	if l := s.list.Load(); l != nil {
		return l.of[n]
	}
	return nil
}

func sameTriggers(a, b []*trigger) bool { return slices.EqualFunc(a, b, (*trigger).is) }

func (l subscribers) Same(as subscribers) bool {
	return maps.EqualFunc(l.of, as.of, sameTriggers)
}

func (l *subscribers) without(was *subscribers) (added []*trigger) {
	for n, on := range l.of {
		for _, t := range on {
			if was == nil || !slices.ContainsFunc(was.of[n], t.is) {
				added = append(added, t)
			}
		}
	}
	return added
}

type fromInput struct {
	evaluating.Trigger
	gate
}

type fromOutput struct {
	of evaluating.Heard
	gate
}

func outputOf(of evaluating.Heard) fromOutput { return fromOutput{of: of} }

func (t fromOutput) onlyWhile(on evaluating.Input[bool]) fromOutput {
	t.while = on
	return t
}

type noOutput struct{}

func (noOutput) listensTo() evaluating.Heard     { return nil }
func (t fromInput) listensTo() evaluating.Heard  { return t.Output }
func (t fromOutput) listensTo() evaluating.Heard { return t.of }

func (t fromInput) wants() wanted { return wanted{stream: string(stateChanges), part: t.Piece} }
func (fromOutput) wants() wanted  { return wanted{} }

func (fromInput) hears(string, occurrence.Observed) bool  { return true }
func (fromOutput) hears(string, occurrence.Observed) bool { return true }

func (t fromInput) shownAs(by *runstatus.Waker)  { by.Stream = t.Name() }
func (t fromOutput) shownAs(by *runstatus.Waker) { by.Stream = t.of.Name() }

type tellsEvaluators struct {
	of        map[string][]Hook
	each      int
	newcomers []Hook
	status    evaluating.Tree
}

type whoTellsWhom struct{ namedValue[tellsEvaluators] }

const howEvaluatorsAreWired = "how the evaluators are wired"

func (*whoTellsWhom) name() string { return howEvaluatorsAreWired }

func (tellsEvaluators) Same(tellsEvaluators) bool { return false }

func (t *tellsEvaluators) whoHears(piece string) []Hook {
	if t == nil {
		return nil
	}
	return t.of[piece]
}
