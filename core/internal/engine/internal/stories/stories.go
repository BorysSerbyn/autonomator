package stories

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func Of(red reporters.TurnedRed, changes []*passing.Change, ledTo evaluating.Led) string {
	changes = whatLed(changes, ledTo)
	lines := []string{"turned red: " + strings.Join(red.Itself, ", ")}
	if len(changes) > 0 {
		lines[0] += ", once " + whatDidIt(red, changes, ledTo)
	}
	if len(red.RedAlready) > 0 {
		lines = append(lines, "red already, and needed by it: "+strings.Join(red.RedAlready, ", "))
	}
	if len(red.WithIt) > 0 {
		lines = append(lines, "with it: "+strings.Join(red.WithIt, ", "))
	}
	steps, others := stepsOf(red, changes, ledTo)
	for _, s := range steps {
		lines = append(lines, s.after(changes[0].Began))
	}
	if others > 0 {
		lines = append(lines, fmt.Sprintf("%d more ran, and turned nothing red", others))
	}
	return strings.Join(append(lines, "notifications: on a line of their own, once they're known"), "\n    ")
}

func whatLed(changes []*passing.Change, ledTo evaluating.Led) []*passing.Change {
	led := slices.DeleteFunc(slices.Clone(changes), func(c *passing.Change) bool {
		return !slices.ContainsFunc(c.Ran, func(ran passing.Ran) bool { return ran.Moved && ledTo[ran.Evaluator] })
	})
	if len(led) == 0 {
		led = slices.Clone(changes)
	}
	slices.SortFunc(led, func(a, b *passing.Change) int { return a.Began.Compare(b.Began) })
	return led
}

type didIt struct {
	of    []string
	parts map[string][]string
	began time.Time
}

func whatDidIt(red reporters.TurnedRed, changes []*passing.Change, ledTo evaluating.Led) string {
	var each []*didIt
	for _, c := range changes {
		is := &didIt{parts: map[string][]string{}, began: c.Began}
		is.changed(c.Of, ledTo)
		if last := len(each) - 1; last >= 0 && slices.Equal(each[last].of, is.of) {
			each[last].changed(c.Of, ledTo)
		} else {
			each = append(each, is)
		}
	}
	var said []string
	for _, is := range each {
		said = append(said, is.says(red.AtTheStart))
	}
	if len(said) == 1 {
		return said[0]
	}
	return some(said, " or ") + ", or more than one of these"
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

func stepsOf(red reporters.TurnedRed, changes []*passing.Change, ledTo evaluating.Led) (steps []*step, others int) {
	all, led := &passing.Change{}, map[string]bool{}
	for _, c := range changes {
		aPieceLed := slices.ContainsFunc(c.Of, func(piece string) bool { return ledTo[piece] })
		for _, ran := range c.Ran {
			all.Through(ran)
			thing, _ := cutLast(ran.Evaluator)
			if ran.Moved && (ran.Health == runstatus.HealthError || ledTo[ran.Evaluator] && (aPieceLed || red.Has(thing))) {
				led[ran.Evaluator] = true
			}
		}
	}
	slices.SortStableFunc(all.Ran, func(a, b passing.Ran) int { return a.At.Compare(b.At) })
	for _, ran := range all.Ran {
		if led[ran.Evaluator] {
			steps = with(steps, ran)
		}
	}
	return steps, len(all.Ran) - len(led)
}

func with(steps []*step, ran passing.Ran) []*step {
	thing, part := cutLast(ran.Evaluator)
	made := cmp.Or(colours[ran.Health], "something new")
	at := slices.IndexFunc(steps, func(s *step) bool { return s.part == part && s.made == made })
	if at < 0 {
		return append(steps, &step{part, made, []string{thing}, ran.At, ran.At})
	}
	s := steps[at]
	s.of, s.last = append(s.of, thing), ran.At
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
