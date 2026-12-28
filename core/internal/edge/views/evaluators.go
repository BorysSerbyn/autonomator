package views

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/evaluatorlayout"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type evaluatorPlace struct {
	name  string
	place evaluatorlayout.Place
}

var evaluatorsInOrder = []evaluatorPlace{
	{"how it's set", evaluatorlayout.First},
	{"what its file says", evaluatorlayout.First},
	{"how its runs go", evaluatorlayout.Second},
	{"what else it knows", evaluatorlayout.Second},
	{"verdict", evaluatorlayout.Verdict},
	{"how its hooks go", evaluatorlayout.First},
	{"status", evaluatorlayout.Status},
}

var evaluatorHeadings = evaluatorlayout.Headings{
	State:      runstatus.Column{Title: "State", Says: "what the app knows"},
	Evaluators: runstatus.Column{Title: "Evaluators", Says: "each works out one thing"},
	Verdict:    runstatus.Column{Title: "Verdict", Says: "on its own"},
	Status:     runstatus.Column{Title: "Status", Says: "with what it needs"},
}

type toldBy struct{ name, says string }

var reporterEnds = map[string]toldBy{
	"log status changes":       {"the log", "Hears of every change, and gets a line when a colour or a problem is different"},
	"notify of status changes": {"notifications", "Hears of every change, and sends one when something turns red, and when it's well again"},
}

const watchReporter = "show the watch"

var ranWords = runstatus.RanWords{
	New:  "Ran in the last change shown: a new output",
	Same: "Ran in the last change shown: the same output, so it stopped here",
	Not:  "Didn't run in the last change shown",
}

var (
	groupOrder = []legendGroup{automationGroup, remoteGroup, sharedGroup, internalGroup}
	kindOrder  = []string{automationPrefix, "plugin", "sign-in", "app", "stream", "permission", "tool"}
)

const evenMilliseconds = 10

type evaluatorsDrawn struct {
	facts    *engine.EvaluatorsFacts
	nodes    map[string]runstatus.Node
	groups   map[string]legendGroup
	each     map[string]*evaluatorlayout.Evaluator
	listened map[string][]string
	said     map[string]string
	health   map[string]runstatus.Health
	shows    string
	laid     *evaluatorlayout.Laid
}

func drawEvaluators(s *runstatus.Status, facts *engine.EvaluatorsFacts, h HowDrawn) {
	if len(s.Nodes) == 0 {
		return
	}
	if facts == nil {
		s.Graph = &runstatus.Graph{Legend: []runstatus.LegendGroup{}, Nothing: "There's nothing to draw until the daemon responds."}
		return
	}
	d := &evaluatorsDrawn{facts: facts, nodes: byKey(s.Nodes), groups: groupsBelowHead(s.Nodes), each: map[string]*evaluatorlayout.Evaluator{}, listened: map[string][]string{}, said: stateWordsOf(facts.Each), health: map[string]runstatus.Health{}}
	closed := h.of(runstatus.DetailEvaluators)
	d.laid = evaluatorlayout.Draw(d.drawing(s.Nodes, closed, h))
	d.laid.Ran = ranWords
	d.describe(closed)
	d.coloured()
	d.changes()
	s.Graph = &runstatus.Graph{IconSize: d.laid.Statuses[headKey].Width, Width: d.laid.Width, Height: d.laid.Height, Legend: closed.legend(d.groups), Evaluators: &d.laid.Evaluators}
	for i, n := range s.Nodes {
		if at, ok := d.laid.Statuses[n.Key]; ok {
			drawn := drawnNode(n, drawing{at: map[string]runstatus.Point{n.Key: {X: at.X, Y: at.Y}}}, nil)
			drawn.Group, drawn.Size, drawn.Says = d.groups[n.Key].word, at.Width, d.statusSays(n)
			s.Nodes[i].Drawn = drawn
		}
	}
}

func (d *evaluatorsDrawn) drawing(nodes []runstatus.Node, closed hiddenGroups, h HowDrawn) *evaluatorlayout.Drawing {
	things := map[string]*evaluatorlayout.Thing{}
	for _, n := range nodes {
		things[n.Key] = &evaluatorlayout.Thing{Key: n.Key, Name: nameOf(n), Icon: drawnKind(n).Icon, Rank: rankOf(n.Key)}
	}
	leads := d.leadingTo(watchReporter)
	for _, e := range d.facts.Each {
		if t := things[e.Of]; t != nil && leads[e.Name] {
			_, name := thingAndPart(e.Name)
			drawn := &evaluatorlayout.Evaluator{Key: e.Name, Name: name, Of: e.Of, Step: e.Step}
			if at := inOrder(name); at < len(evaluatorsInOrder) {
				drawn.Place = evaluatorsInOrder[at].place
			}
			for _, piece := range e.State {
				said := d.said[piece]
				if from, _ := thingAndPart(piece); from != e.Of {
					said = cmp.Or(heardElsewhere[piece], said)
				}
				drawn.State = append(drawn.State, evaluatorlayout.Piece{Key: piece, Name: said})
				d.listened[piece] = append(d.listened[piece], e.Name)
			}
			d.health[e.Name] = e.Health
			t.Evaluators, d.each[e.Name] = append(t.Evaluators, drawn), drawn
		}
	}
	for _, e := range d.facts.Each {
		if d.each[e.Name] != nil {
			for _, heard := range e.Outputs {
				if of := d.each[heard]; of != nil {
					d.each[e.Name].Hears = append(d.each[e.Name].Hears, of)
				}
			}
		}
	}
	for _, t := range things {
		slices.SortStableFunc(t.Evaluators, func(a, b *evaluatorlayout.Evaluator) int { return cmp.Compare(inOrder(a.Name), inOrder(b.Name)) })
	}
	head := nodes[0]
	drawing := &evaluatorlayout.Drawing{Open: h.Open, Tall: h.Tall, Headings: evaluatorHeadings,
		App:   evaluatorlayout.App{Thing: *things[head.Key], Summary: head.Summary},
		Clock: evaluatorlayout.Clock{Tick: theLastTick, Name: "The clock's last tick", Icon: edge.IconClock}}
	drawing.App.Name = product.Name
	for _, r := range d.facts.Reporters {
		for _, out := range r.Outputs {
			if end, told := reporterEnds[r.Name]; told && leads[out] {
				drawing.App.Ends = append(drawing.App.Ends, evaluatorlayout.End{Key: r.Name, Name: end.name, Hears: d.each[out]})
			} else if r.Name == watchReporter {
				drawing.App.Shows, d.shows = d.each[out], out
			}
		}
	}
	for _, g := range groupOrder {
		group := evaluatorlayout.Group{Word: g.word, Title: g.Title, Closed: closed[g]}
		evaluators := 0
		for _, n := range nodes[1:] {
			if t := things[n.Key]; d.groups[n.Key] == g && len(t.Evaluators) > 0 {
				group.Each, evaluators = append(group.Each, t), evaluators+len(t.Evaluators)
			}
		}
		if len(group.Each) == 0 {
			continue
		}
		group.Things, group.Evaluators = counted(len(group.Each), "thing"), counted(evaluators, "evaluator")
		slices.SortFunc(group.Each, func(a, b *evaluatorlayout.Thing) int {
			return cmp.Or(cmp.Compare(kindRank(a.Key), kindRank(b.Key)), cmp.Compare(a.Key, b.Key))
		})
		drawing.Groups = append(drawing.Groups, group)
	}
	return drawing
}

func (d *evaluatorsDrawn) leadingTo(reporter string) map[string]bool {
	hears := map[string][]string{}
	for _, e := range d.facts.Each {
		hears[e.Name] = e.Outputs
	}
	leads := map[string]bool{}
	var down func(names []string)
	down = func(names []string) {
		for _, name := range names {
			if !leads[name] {
				leads[name] = true
				down(hears[name])
			}
		}
	}
	for _, r := range d.facts.Reporters {
		if r.Name == reporter {
			down(r.Outputs)
		}
	}
	return leads
}

func inOrder(name string) int {
	at := slices.IndexFunc(evaluatorsInOrder, func(p evaluatorPlace) bool { return p.name == name })
	if at < 0 {
		return len(evaluatorsInOrder)
	}
	return at
}

func counted(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func nameOf(n runstatus.Node) string { return cmp.Or(n.Name, drawnKind(n).Title) }

func kindRank(key string) int {
	at := slices.IndexFunc(kindOrder, func(kind string) bool { return isOfKind(key, kind) })
	if at < 0 {
		return len(kindOrder)
	}
	return at
}

func rankOf(key string) evaluatorlayout.Rank {
	switch {
	case isOfKind(key, automationPrefix):
		return evaluatorlayout.Needing
	case isOfKind(key, "plugin"), isOfKind(key, "tool"):
		return evaluatorlayout.NeededNext
	case isOfKind(key, "sign-in"):
		return evaluatorlayout.NeededBesides
	}
	return evaluatorlayout.NeededByMany
}

func listed(all []string) string {
	switch n := len(all); {
	case n < 2:
		return strings.Join(all, "")
	case n > 5:
		return strings.Join(all[:4], ", ") + fmt.Sprintf(" and %d more", n-4)
	default:
		return strings.Join(all[:n-1], ", ") + " and " + all[n-1]
	}
}

func (d *evaluatorsDrawn) thingLabel(key string) string {
	n := d.nodes[key]
	if n.Key == headKey || n.Name == "" {
		return drawnKind(n).Title
	}
	return drawnKind(n).Title + " · " + n.Name
}

func (d *evaluatorsDrawn) statusSays(n runstatus.Node) []string {
	if n.Key == headKey {
		return nil
	}
	var needs []string
	for _, b := range n.Below {
		if below, ok := d.nodes[b]; ok {
			needs = append(needs, "the "+words.Uncapitalize(drawnKind(below).Title)+" "+nameOf(below))
		}
	}
	if len(needs) == 0 {
		return []string{"Its verdict"}
	}
	return []string{"Its verdict, and how these are: " + listed(needs)}
}

func (d *evaluatorsDrawn) describe(closed hiddenGroups) {
	for i := range d.laid.Rows {
		r := &d.laid.Rows[i]
		if r.Press == nil {
			continue
		}
		for g, isClosed := range closed {
			if r.Press.Word != g.word || r.Press.Flag == "open" {
				continue
			}
			if r.Label = g.Title; isClosed {
				r.Says = []string{r.Title.Words[1].Text + ". Click to see each on a line of its own"}
			} else {
				r.Says = []string{"Click to put them all on one line"}
			}
		}
	}
	for i := range d.laid.State {
		m := &d.laid.State[i]
		thing, isBar := evaluatorlayout.BarOver(m.Key)
		if !isBar {
			d.describePiece(m)
			continue
		}
		n, isThing := d.nodes[thing]
		if !isThing {
			m.Label = "State"
			m.Says = []string{"Of all in the group. Click the line to see each"}
			continue
		}
		pieces := map[string]bool{}
		for _, e := range d.facts.Each {
			if e.Of == n.Key && d.each[e.Name] != nil {
				for _, piece := range e.State {
					pieces[piece] = true
				}
			}
		}
		m.Label, m.Says = nameOf(n), []string{counted(len(pieces), "piece") + " of state. Click the line to see each"}
	}
	for i := range d.laid.Each {
		m := &d.laid.Each[i]
		e := d.each[m.Key]
		if e == nil {
			m.Label, m.Says = m.Words.Text, []string{"Click the line to see each"}
			continue
		}
		var hears []string
		statuses := 0
		for _, heard := range e.Hears {
			if heard.Place == evaluatorlayout.Status && heard.Of != e.Of {
				statuses++
			} else {
				hears = append(hears, heard.Name)
			}
		}
		for _, p := range e.State {
			hears = append(hears, p.Name)
		}
		if statuses == 1 {
			hears = slices.Insert(hears, 0, "1 status")
		} else if statuses > 1 {
			hears = slices.Insert(hears, 0, fmt.Sprintf("%d statuses", statuses))
		}
		m.Label, m.Says = e.Name, []string{d.thingLabel(e.Of), "Listens to " + listed(hears)}
	}
	for i := range d.laid.Ends {
		m := &d.laid.Ends[i]
		m.Label, m.Says = m.Words.Text, []string{reporterEnds[m.Key].says}
	}
}

func (d *evaluatorsDrawn) describePiece(m *runstatus.Mark) {
	piece, by := evaluatorlayout.PieceOf(m.Key)
	thing, _ := thingAndPart(piece)
	var names []string
	for _, e := range d.listened[piece] {
		if name := d.each[e].Name; !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	heard := listed(names)
	if n := len(d.listened[piece]); n > 5 {
		heard = counted(n, "evaluator")
	}
	of := "State of " + nameOf(d.nodes[thing])
	if piece == theLastTick {
		of = "State"
	}
	m.Label = d.said[piece]
	if d.each[by] != nil && thing != d.each[by].Of {
		m.Label = cmp.Or(heardElsewhere[piece], m.Label)
	}
	m.Says = []string{of + ". Heard by " + heard}
}

func (d *evaluatorsDrawn) coloured() {
	for i := range d.laid.Lines {
		f := &d.laid.Lines[i]
		if _, toAnEnd := reporterEnds[f.To]; toAnEnd || f.Unseen {
			continue
		}
		is := d.health[f.From]
		if n, isStatus := d.nodes[f.From]; isStatus {
			is = n.Status.Health
		}
		if is == runstatus.HealthError || is == runstatus.HealthAttention {
			f.Health = is
		}
	}
}

func (d *evaluatorsDrawn) changes() {
	for _, went := range d.facts.Changes {
		c := evaluatorlayout.Change{State: d.drawnOf(went.State), Told: went.Told, Ran: map[string]evaluatorlayout.Run{}}
		fresh, quiet, took := 0, true, time.Duration(0)
		for _, r := range went.Ran {
			if d.each[r.Evaluator] != nil {
				c.Ran[r.Evaluator] = evaluatorlayout.Run{New: r.New, Health: r.Health}
				took = max(took, r.After)
				if r.New {
					fresh++
					quiet = quiet && r.Evaluator == d.shows
				}
			}
		}
		if len(c.Ran) == 0 {
			continue
		}
		name, what := d.whatChanged(c.State)
		is := runstatus.Change{Key: went.Began.UTC().Format(time.RFC3339Nano), At: went.Began.Local().Format(time.TimeOnly), Quiet: quiet,
			Name: name, What: what, Changed: "Changed: " + what, Took: fmt.Sprintf("%d of %d evaluators ran, in %s", len(c.Ran), len(d.each), milliseconds(took)), Play: d.laid.Play(c)}
		if fresh > 0 {
			is.New = fmt.Sprintf("%d worked out something new and passed it on", fresh)
		}
		if same := len(c.Ran) - fresh; same > 0 {
			is.Same = fmt.Sprintf("%d got the same as before and passed nothing on", same)
		}
		d.laid.Changes = append(d.laid.Changes, is)
	}
}

func (d *evaluatorsDrawn) drawnOf(state []string) (drawn []string) {
	for _, piece := range state {
		if len(d.listened[piece]) > 0 {
			drawn = append(drawn, piece)
		}
	}
	return drawn
}

func milliseconds(took time.Duration) string {
	ms := float64(took) / float64(time.Millisecond)
	if ms < 0.1 {
		return "less than 0.1 ms"
	}
	if ms < evenMilliseconds {
		return fmt.Sprintf("%.1f ms", ms)
	}
	return fmt.Sprintf("%.0f ms", ms)
}

func (d *evaluatorsDrawn) whatChanged(state []string) (name, what string) {
	parts := map[string][]string{}
	var most string
	for _, piece := range state {
		thing, part := thingAndPart(piece)
		if _, drawn := d.nodes[thing]; !drawn {
			continue
		}
		if parts[thing] = append(parts[thing], part); len(parts[thing]) > len(parts[most]) {
			most = thing
		}
	}
	if most == "" {
		return "the app", "what it's made of"
	}
	if slices.Contains(state, theLastTick) && len(parts[most]) == 1 {
		return "the clock", theTickSaid
	}
	inOrder := slices.SortedStableFunc(slices.Values(parts[most]), func(a, b string) int { return cmp.Compare(saidRank(a), saidRank(b)) })
	var said []string
	for _, part := range inOrder {
		if word := d.said[most+": "+part]; !slices.Contains(said, word) {
			said = append(said, word)
		}
	}
	if name = nameOf(d.nodes[most]); most == headKey {
		name = "the app"
	}
	return name, listed(said)
}

func saidRank(part string) int {
	if at := slices.Index(firstSaid, part); at >= 0 {
		return at
	}
	return len(firstSaid)
}
