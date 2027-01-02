package stories

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type story struct {
	red, withIt, redAlready []string
	by                      []passing.Change
	steps                   []passing.Ran
	ledTo                   evaluating.Led
}

func Of(red []reporters.TurnedRed, since time.Time, changes []passing.Change, leadsTo func(thing string) evaluating.Tree) (lines []string) {
	var each []*story
	for _, r := range red {
		s := &story{ledTo: evaluating.Led{}}
		if r.JudgedAt != "" {
			s = whatLedTo(leadsTo(r.JudgedAt), since, changes)
		}
		if at := slices.IndexFunc(each, s.sameChanges); at >= 0 {
			each[at].takesIn(s)
			s = each[at]
		} else {
			each = append(each, s)
		}
		s.red, s.withIt, s.redAlready = append(s.red, r.Key), union(s.withIt, r.WithIt), union(s.redAlready, r.RedAlready)
	}
	for _, s := range each {
		lines = append(lines, s.told(since.IsZero()))
	}
	return lines
}

func whatLedTo(status evaluating.Tree, since time.Time, changes []passing.Change) *story {
	s := &story{ledTo: status.Has}
	var turns []passing.Ran
	for _, c := range changes {
		for _, ran := range c.Ran {
			if ran.Evaluator == status.Top && ran.Moved && ran.At.After(since) {
				turns = append(turns, ran)
			}
		}
	}
	if len(turns) == 0 {
		return s
	}
	slices.SortFunc(turns, func(a, b passing.Ran) int { return a.At.Compare(b.At) })
	for _, ran := range slices.Backward(turns) {
		if turnedRed(ran) {
			turns = []passing.Ran{ran}
			break
		}
	}
	last := turns[len(turns)-1]
	for _, c := range changes {
		if !slices.ContainsFunc(c.Ran, func(ran passing.Ran) bool { return slices.Contains(turns, ran) }) {
			continue
		}
		s.by = append(s.by, c)
		for _, ran := range c.Ran {
			if ran.Moved && status.Has[ran.Evaluator] && !ran.At.After(last.At) {
				s.steps = union(s.steps, []passing.Ran{ran})
			}
		}
	}
	slices.SortFunc(s.by, func(a, b passing.Change) int { return a.Began.Compare(b.Began) })
	return s
}

func (s *story) sameChanges(as *story) bool {
	return slices.EqualFunc(s.by, as.by, func(a, b passing.Change) bool { return a.Began.Equal(b.Began) })
}

func (s *story) takesIn(other *story) {
	s.steps = union(s.steps, other.steps)
	ledTo := maps.Clone(s.ledTo)
	maps.Copy(ledTo, other.ledTo)
	s.ledTo = ledTo
}

func (s *story) told(atTheStart bool) string {
	lines := []string{"turned red: " + strings.Join(s.red, ", ")}
	if len(s.by) > 0 {
		lines[0] += ", once " + s.whatDidIt(atTheStart)
	}
	if len(s.redAlready) > 0 {
		lines = append(lines, "red already, and needed by it: "+strings.Join(s.redAlready, ", "))
	}
	if len(s.withIt) > 0 {
		lines = append(lines, "with it: "+strings.Join(s.withIt, ", "))
	}
	ran := map[string]bool{}
	for _, c := range s.by {
		for _, r := range c.Ran {
			ran[r.Evaluator] = true
			if thing, _ := cutLast(r.Evaluator); turnedRed(r) && (slices.Contains(s.red, thing) || slices.Contains(s.withIt, thing)) {
				s.steps = union(s.steps, []passing.Ran{r})
			}
		}
	}
	slices.SortStableFunc(s.steps, func(a, b passing.Ran) int { return a.At.Compare(b.At) })
	var steps []*step
	for _, r := range s.steps {
		steps = with(steps, r)
		delete(ran, r.Evaluator)
	}
	for _, step := range steps {
		lines = append(lines, step.after(s.by[0].Began))
	}
	if len(ran) > 0 {
		lines = append(lines, fmt.Sprintf("%d more ran", len(ran)))
	}
	return strings.Join(lines, "\n    ")
}

func union[V comparable](all, more []V) []V {
	for _, v := range more {
		if !slices.Contains(all, v) {
			all = append(all, v)
		}
	}
	return all
}

func (s *story) whatDidIt(atTheStart bool) string {
	var each []*didIt
	for _, c := range s.by {
		is := &didIt{parts: map[string][]string{}, began: c.Began}
		is.changed(c.Of, s.ledTo)
		if at := slices.IndexFunc(each, func(d *didIt) bool { return slices.Equal(d.of, is.of) }); at >= 0 {
			each[at].changed(c.Of, s.ledTo)
		} else {
			each = append(each, is)
		}
	}
	var said []string
	for _, is := range each {
		said = append(said, is.says(atTheStart))
	}
	if len(said) == 1 {
		return said[0]
	}
	return some(said, " or ") + ", or more than one of these"
}

type didIt struct {
	of    []string
	parts map[string][]string
	began time.Time
}

func (d *didIt) changed(pieces []string, ledTo evaluating.Led) {
	for _, piece := range pieces {
		thing, part := cutLast(piece)
		if !ledTo[piece] || slices.Contains(d.parts[thing], part) {
			continue
		}
		if !slices.Contains(d.of, thing) {
			d.of = append(d.of, thing)
		}
		d.parts[thing] = append(d.parts[thing], part)
	}
}

func (d *didIt) says(atTheStart bool) string {
	at := " at " + d.began.Format("15:04:05.000")
	switch {
	case len(d.of) > 0:
		var things []string
		for _, thing := range d.of {
			things = append(things, thing+": "+strings.Join(d.parts[thing], ", "))
		}
		return some(things, "; ") + " changed" + at
	case atTheStart:
		return "the app started" + at
	}
	return "what the app is made of changed" + at
}

type step struct {
	part, made  string
	of          []string
	first, last time.Time
}

func with(steps []*step, ran passing.Ran) []*step {
	thing, part := cutLast(ran.Evaluator)
	made := cmp.Or(colours[runstatus.Health(ran.Is)], "something new")
	if runstatus.Health(ran.Is) == runstatus.HealthError && !turnedRed(ran) {
		made = "still red"
	}
	at := slices.IndexFunc(steps, func(s *step) bool { return s.part == part && s.made == made })
	if at < 0 {
		return append(steps, &step{part, made, []string{thing}, ran.At, ran.At})
	}
	s := steps[at]
	s.of, s.last = union(s.of, []string{thing}), ran.At
	return steps
}

func (s *step) after(began time.Time) string {
	took := func(at time.Time) string {
		return fmt.Sprintf("%.1f", float64(at.Sub(began))/float64(time.Millisecond))
	}
	when := "+" + took(s.first)
	if took(s.last) != took(s.first) {
		when += " to " + took(s.last)
	}
	return fmt.Sprintf("%-17s %s: %s → %s", when+" ms", some(s.of, ", "), s.part, s.made)
}

var colours = map[runstatus.Health]string{
	runstatus.HealthError:     "red",
	runstatus.HealthAttention: "yellow",
	runstatus.HealthOK:        "green",
	runstatus.HealthNone:      "grey",
}

const atMostNamed = 5

func some(all []string, between string) string {
	if more := len(all) - atMostNamed + 1; more > 1 {
		return strings.Join(all[:len(all)-more], between) + fmt.Sprintf(" and %d more", more)
	}
	return strings.Join(all, between)
}

func cutLast(name string) (thing, part string) {
	at := strings.LastIndex(name, ": ")
	return name[:at], name[at+2:]
}

func turnedRed(ran passing.Ran) bool {
	return ran.Moved && runstatus.Health(ran.Was) != runstatus.HealthError && runstatus.Health(ran.Is) == runstatus.HealthError
}
