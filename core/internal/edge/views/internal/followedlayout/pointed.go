package followedlayout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type ways struct {
	*layout
	into, outOf map[string][]int
}

func (l *layout) ways() ways {
	w := ways{layout: l, into: map[string][]int{}, outOf: map[string][]int{}}
	for i, is := range l.lines {
		if !is.Dashed {
			w.into[is.To] = append(w.into[is.To], i)
			w.outOf[is.From] = append(w.outOf[is.From], i)
		}
	}
	return w
}

func (w ways) joined(from []*mark) []int {
	found, met := make([]bool, len(w.lines)), map[string]bool{}
	follow := func(by map[string][]int, next func(*line) string) {
		seen, left := map[string]bool{}, []string{}
		for _, m := range from {
			left = append(left, m.Key)
			met[m.Key] = true
		}
		for len(left) > 0 {
			key := left[len(left)-1]
			if left = left[:len(left)-1]; seen[key] {
				continue
			}
			seen[key], met[key] = true, true
			for _, i := range by[key] {
				found[i] = true
				left = append(left, next(w.lines[i]))
			}
		}
	}
	follow(w.into, func(is *line) string { return is.From })
	follow(w.outOf, func(is *line) string { return is.To })
	var joined []int
	for i, is := range found {
		if is && w.belongs(w.lines[i], met) {
			joined = append(joined, i)
		}
	}
	return joined
}

func (w ways) belongs(is *line, met map[string]bool) bool {
	if is.forOnly == nil && is.forPieces == nil || met[is.To] && len(met) == 1 {
		return true
	}
	return slices.ContainsFunc(is.forOnly, func(e *Evaluator) bool { return w.holds[e] != nil && met[w.holds[e].Key] }) ||
		slices.ContainsFunc(is.forPieces, func(p string) bool { return w.pieceAt[p] != nil && met[w.pieceAt[p].Key] })
}

func (l *layout) leads(from []*mark) (to []string) {
	for _, end := range l.Ends {
		if slices.ContainsFunc(from, func(m *mark) bool {
			return slices.ContainsFunc(m.evaluators, func(e *Evaluator) bool { return end.Led[e.Name] }) || slices.ContainsFunc(m.pieces, func(p string) bool { return end.Led[p] })
		}) {
			to = append(to, end.Word)
		}
	}
	if len(to) == len(l.Ends) {
		return nil
	}
	return to
}

func (l *layout) saysWhenPointedAt() {
	w, inRow := l.ways(), map[string][]*mark{}
	for _, m := range l.marks {
		if m.Row != "" {
			inRow[m.Row] = append(inRow[m.Row], m)
		}
		if m.inside || m.Kind == reached && m.with != nil {
			continue
		}
		only := []*mark{m}
		l.nameOf(m)
		m.Joined = w.joined(only)
		if m.Leads == nil {
			m.Leads = l.leads(only)
		}
		if m.Ran == "" {
			m.Ran = l.whatItDid(m)
		}
	}
	for i := range l.rows {
		r := &l.rows[i]
		if marks := inRow[r.Key]; len(marks) > 0 {
			r.Joined, r.Leads = w.joined(marks), l.leads(marks)
			if r.Label == "" {
				r.Label = words.Capitalize(l.rowNames[r.Key])
			}
		}
	}
}

func (l *layout) nameOf(m *mark) {
	switch {
	case m.Label != "":
	case len(m.evaluators) == 1:
		l.ofAnEvaluator(m, m.evaluators[0])
	case len(m.pieces) == 1:
		piece := m.pieces[0]
		m.Label = words.Capitalize(l.Says(piece))
		if t := l.things[thingOf(piece)]; t != nil && piece != l.Tick {
			m.Says = []string{"State of " + calledShort(t)}
		}
	}
	if to := l.leads([]*mark{m}); len(to) > 0 && m.Kind != endOfAll && m.Kind != app && m.Leads == nil {
		var titles []string
		for _, word := range to {
			titles = append(titles, graphOf(word).title)
		}
		m.Says = append(slices.Clone(m.Says), "Leads to "+strings.Join(titles, ", "))
	}
}

func calledShort(t *Thing) string {
	if t.Key == theApp {
		return "the app"
	}
	return t.Name
}

func called(t *Thing) string {
	if t.Key == theApp {
		return "The app"
	}
	return t.Called + " · " + t.Name
}

func (l *layout) ofAnEvaluator(m *mark, e *Evaluator) {
	m.Label = words.Capitalize(e.Part)
	if len(m.Says) == 0 {
		m.Says = []string{called(e.Of)}
	}
	var hears []string
	add := func(says string) {
		if !slices.Contains(hears, says) {
			hears = append(hears, says)
		}
	}
	for _, heard := range e.Hears {
		if heard.Of == e.Of {
			add(heard.Part)
		} else {
			add(heard.Part + " of " + calledShort(heard.Of))
		}
	}
	for _, piece := range e.State {
		add(l.Says(piece))
	}
	if m.inFull == "" && len(hears) > 0 {
		m.Says = append(slices.Clone(m.Says), "Listens to "+shortly(hears))
	}
	if m.Opens != nil && m.Does == "" {
		m.Does = "Click for its page"
	}
}

func shortly(all []string) string {
	if len(all) > 5 {
		return strings.Join(all[:4], ", ") + fmt.Sprintf(" and %d more", len(all)-4)
	}
	return strings.Join(all, ", ")
}

func (l *layout) whatItDid(m *mark) string {
	if l.shown == nil || len(m.evaluators) == 0 || m.Kind == box {
		return ""
	}
	ran, fresh := false, false
	for _, e := range m.evaluators {
		if is, did := l.shown.Ran[e.Name]; did {
			ran, fresh = true, fresh || is.New
		}
	}
	switch {
	case fresh:
		return "Ran in the change shown: something new"
	case ran:
		return "Ran in the change shown: the same as before, so it stopped here"
	}
	return "Didn't run in the change shown"
}

func (l *layout) stoodFor() {
	for _, m := range l.marks {
		if m.Was != nil || m.Kind == reached || m.Kind == box && len(m.evaluators) == 0 {
			continue
		}
		var was []string
		add := func(key string) {
			if key != m.Key && !slices.Contains(was, key) {
				was = append(was, key)
			}
		}
		if len(m.evaluators) > 0 {
			e := m.evaluators[0]
			add(e.Name)
			for _, end := range l.Ends {
				if end.Shows == e {
					add(endOf(end.Word))
				}
			}
			for _, key := range l.foldsOf(e.Of) {
				add("evaluators of " + key)
			}
			if slices.Contains(l.lastSteps(), e) {
				add(theCircle)
				add(endOf(engine.EndStatus))
			}
			add(allOf + kindIn(e.Of))
		} else if len(m.pieces) > 0 {
			piece := m.pieces[0]
			add(piece)
			if t := l.things[thingOf(piece)]; t != nil {
				add(stateOf + t.Key)
				for _, key := range l.foldsOf(t) {
					add(stateOf + key)
				}
			}
			add("state of all " + l.pieceKind(piece))
		}
		m.Was = was
	}
}

func (l *layout) foldsOf(t *Thing) []string {
	switch {
	case t.Key == theApp:
		return nil
	case isAutomation(t), isBesideOne(t):
		return []string{aFold + string(Automations), "rows folded"}
	case t.Group == Shared, t.Group == Internal:
		return []string{aFold + string(t.Group), "needs folded"}
	case t.Group == Remotes:
		return nil
	}
	return []string{aFold + needs, "needs folded"}
}
