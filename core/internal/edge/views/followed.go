package views

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/followedlayout"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	leastWidth  = 340
	leastHeight = 200
)

func CheckFollowed(asked runstatus.FollowedAsked) error {
	if !followedlayout.Known(asked.Graph) {
		return fmt.Errorf("%q isn't something that's followed: leave it out for all of them in one", asked.Graph)
	}
	if asked.Width <= 0 || asked.Height <= 0 {
		return errors.New("the evaluators are drawn for the room there is, so it takes a --width and a --height. If the relay or an app asked, it's older than this core and doesn't give them: update it")
	}
	return nil
}

func Following(s *engine.StatusFacts) func(runstatus.FollowedAsked) *runstatus.Status {
	is := s.Status
	is.Nodes = slices.Clone(s.Nodes[:min(1, len(s.Nodes))])
	is.Graph = &runstatus.Graph{Legend: []runstatus.LegendGroup{}, Views: viewsWith(s.DevMode)}
	for i := range is.Nodes {
		is.Nodes[i].Summary = nodeSummary(is.Nodes[i])
		is.Nodes[i].TendedBy, is.Nodes[i].Problems, is.Nodes[i].ProblemsBelow = nil, nil, nil
	}
	if s.Evaluators == nil || len(s.Nodes) == 0 {
		is.Graph.Nothing = "There's nothing to draw until the daemon responds."
		return func(runstatus.FollowedAsked) *runstatus.Status { return &is }
	}
	model := (&followed{facts: s.Evaluators, nodes: byKey(s.Nodes), groups: groupsBelowHead(s.Nodes), now: time.Now()}).model(words.Capitalize(is.Nodes[0].Summary))
	return func(asked runstatus.FollowedAsked) *runstatus.Status {
		drawn, graph := is, *is.Graph
		asked.Width, asked.Height = max(leastWidth, asked.Width), max(leastHeight, asked.Height)
		graph.Followed = followedlayout.Draw(model, asked)
		graph.Width, graph.Height = graph.Followed.Width, graph.Followed.Height
		drawn.Graph = &graph
		return &drawn
	}
}

type followed struct {
	facts  *engine.EvaluatorsFacts
	nodes  map[string]runstatus.Node
	groups map[string]legendGroup
	each   map[string]*followedlayout.Evaluator
	now    time.Time
}

func (f *followed) model(summary string) *followedlayout.Model {
	said := stateWordsOf(f.facts)
	m := &followedlayout.Model{Tick: f.facts.LastTick, Status: summary, Waiting: map[string]bool{}, Elsewhere: heardElsewhere,
		Says: func(piece string) string { return said[piece] }}
	f.evaluators(m)
	led := f.facts.WhatLeadsToEach()
	for _, end := range f.facts.Ends {
		m.Ends = append(m.Ends, followedlayout.End{Word: end.Word, Shows: f.each[end.Shows], Reached: f.each[end.Reached], Led: led[end.Word]})
		f.seen(m, end)
	}
	for _, c := range f.facts.Changes {
		is := f.change(c, said)
		for _, end := range m.Ends {
			if slices.ContainsFunc(c.Ran, func(r engine.RanFacts) bool { return end.Led[r.Evaluator] }) {
				is.Through[end.Word] = slices.Contains(c.Reached, end.Word)
			}
		}
		m.Changes = append(m.Changes, is)
	}
	return m
}

func (f *followed) evaluators(m *followedlayout.Model) {
	f.each = map[string]*followedlayout.Evaluator{}
	things := map[string]*followedlayout.Thing{}
	for _, e := range f.facts.Each {
		t := things[e.Of]
		if t == nil {
			t = f.thing(e.Of)
			things[e.Of] = t
			m.Things = append(m.Things, t)
		}
		_, part := thingAndPart(e.Name)
		is := &followedlayout.Evaluator{Name: e.Name, Part: part, Of: t, Step: e.Step, State: e.State, Tells: e.Tells, Health: e.Health}
		t.Evaluators, f.each[e.Name] = append(t.Evaluators, is), is
		m.Each = append(m.Each, is)
	}
	for i, e := range f.facts.Each {
		for _, heard := range e.Outputs {
			if from := f.each[heard]; from != nil {
				m.Each[i].Hears, from.HeardBy = append(m.Each[i].Hears, from), append(from.HeardBy, m.Each[i])
			}
		}
	}
}

func (f *followed) thing(key string) *followedlayout.Thing {
	kind, name, has := strings.Cut(key, ":")
	if !has {
		kind, name = "", key
	}
	n, inTheTree := f.nodes[key]
	if !inTheTree {
		n = runstatus.Node{Key: key, Name: name}
	}
	drawn := drawnKind(n)
	t := &followedlayout.Thing{Key: key, Name: nameOf(n), Kind: kind, Called: drawn.Title, Icon: drawn.Icon, Group: followedlayout.Group(f.groups[key].word)}
	switch kind {
	case historyPrefix:
		t.Icon = edge.IconHistory
	case toDoPrefix:
		t.Icon = edge.IconChecklist
	}
	if drawn == otherInternal {
		t.Icon = edge.IconGear
	}
	if inTheTree {
		t.Opens = nodeOpens(n)
	}
	switch {
	case kind == remotePrefix:
		t.Group = followedlayout.Remotes
	case t.Group == "":
		t.Group = followedlayout.Internal
	}
	return t
}

func (f *followed) change(c engine.ChangeFacts, said map[string]string) *followedlayout.Change {
	is := &followedlayout.Change{Key: changeKey(c.Began), At: c.Began.Local().Format(time.TimeOnly), Of: c.State, Ran: map[string]followedlayout.Ran{}, Through: map[string]bool{}, Quiet: len(c.Reached) == 0}
	is.Name, is.What = f.whatChanged(c.State, said)
	took := time.Duration(0)
	for _, r := range c.Ran {
		took = max(took, r.After)
		is.Ran[r.Evaluator] = followedlayout.Ran{New: r.New, Health: r.Health}
	}
	if is.Took = milliseconds(took); c.Because != nil {
		is.Because = changeKey(*c.Because)
	}
	return is
}

func changeKey(began time.Time) string { return began.UTC().Format(time.RFC3339Nano) }

func (f *followed) whatChanged(state []string, said map[string]string) (name, what string) {
	parts := map[string][]string{}
	var most string
	for _, piece := range state {
		thing, part := thingAndPart(piece)
		if parts[thing] = append(parts[thing], part); most == "" || matters(thing, parts[thing]) > matters(most, parts[most]) {
			most = thing
		}
	}
	switch {
	case most == "":
		return "the app", "what it's made of"
	case slices.Equal(state, []string{f.facts.LastTick}):
		return "the clock", "its last tick"
	case isOfKind(most, "tool") && slices.Contains(parts[most], "the notices"):
		return "notifications", "what was sent"
	}
	slices.SortStableFunc(parts[most], func(a, b string) int { return cmp.Compare(saidRank(a), saidRank(b)) })
	var whats []string
	for _, part := range parts[most] {
		if word := cmp.Or(said[most+": "+part], part); !slices.Contains(whats, word) {
			whats = append(whats, word)
		}
	}
	if most == headKey {
		return "the app", listed(whats)
	}
	return f.thing(most).Name, listed(whats)
}

func matters(thing string, parts []string) int {
	if isOfKind(thing, automationPrefix) {
		return len(parts) + 1000
	}
	return len(parts)
}

func shownIn[Shown any](end engine.EndFacts) (is Shown) {
	_ = json.Unmarshal(end.Shown, &is)
	return is
}

type ofTheDay[Of any] struct {
	Is Of `json:"is"`
}

func (f *followed) seen(m *followedlayout.Model, end engine.EndFacts) {
	seen := &m.Seen
	switch end.Word {
	case engine.EndAutomations:
		for _, h := range shownIn[struct{ Rows []engine.HookFacts }](end).Rows {
			seen.Automations = append(seen.Automations, followedlayout.Row{Name: h.Name, Says: words.Capitalize(nodeSummary(h.Node)), Health: h.Health, Remote: h.Remote, By: f.each[automationPrefix+":"+h.Name+": "+engine.ItsRow]})
		}
		slices.SortStableFunc(seen.Automations, byName)
	case engine.EndStreams:
		for _, s := range shownIn[struct{ Rows []engine.StreamFacts }](end).Rows {
			health, says := streamStands(s)
			if health == runstatus.HealthOK {
				says = listeners(len(s.Dependents))
			}
			seen.Streams = append(seen.Streams, followedlayout.Row{Name: s.Name, Says: says, Health: health, Remote: s.Remote, By: f.each["stream:"+s.Name+": "+engine.ItsRow]})
		}
		slices.SortStableFunc(seen.Streams, byName)
	case engine.EndNotifications:
		f.notices(m, shownIn[notifications.File](end))
	case engine.EndRemotes:
		for _, r := range shownIn[ofTheDay[[]runstatus.Remote]](end).Is {
			seen.Remotes = append(seen.Remotes, f.remote(r))
		}
	case engine.EndSetup:
		for _, p := range shownIn[[]engine.SetupProblem](end) {
			seen.Setup = append(seen.Setup, followedlayout.ToSetUp{Title: words.Capitalize(p.Text), Fix: words.Capitalize(Fix(p.FixSaid))})
		}
	case engine.EndProviders:
		for _, p := range shownIn[ofTheDay[[]engine.Provider]](end).Is {
			seen.Providers = append(seen.Providers, followedlayout.Row{Name: p.Title, Says: providerHealth(p), Health: p.Health, By: f.each[providerPrefix+":"+p.Name+": "+engine.ItsRow]})
		}
		slices.SortStableFunc(seen.Providers, byName)
	case engine.EndUpdates:
		seen.Update = f.update(Update(shownIn[engine.UpdateFacts](end)))
	case engine.EndUsage:
		seen.Usage = usageSeen(Usage(shownIn[ofTheDay[usage.Report]](end).Is, f.now))
	}
}

func byName(a, b followedlayout.Row) int { return cmp.Compare(a.Name, b.Name) }

func listeners(n int) string {
	switch n {
	case 0:
		return "Nothing listens"
	case 1:
		return "1 " + edge.Noun + " listens"
	}
	return fmt.Sprintf("%d %s listen", n, edge.Nouns)
}

func (f *followed) notices(m *followedlayout.Model, file notifications.File) {
	lastSent := time.Time{}
	for _, n := range file.Notifications {
		if n.At.After(lastSent) {
			lastSent = n.At
		}
	}
	for _, n := range file.List(notifications.Filter{}, 0) {
		by := product.Name
		if n.Hook != "" && n.Source == notifications.SourceRun {
			by = n.Hook
		}
		is := followedlayout.Notice{Title: n.Title, Body: cmp.Or(n.Body, "From "+by), At: words.When(n.At, f.now), Waits: n.Waiting, New: n.At.Equal(lastSent)}
		if m.Seen.Notices = append(m.Seen.Notices, is); is.Waits {
			m.Waiting[n.Hook] = true
		}
	}
}

func (f *followed) remote(r runstatus.Remote) followedlayout.Remote {
	is := followedlayout.Remote{Name: r.Name, Says: words.Capitalize(string(r.State)), Health: runstatus.HealthOK}
	switch n, inTheTree := f.nodes[remotePrefix+":"+r.Name]; {
	case len(r.Problems) > 0:
		is.Says, is.Health = strings.TrimPrefix(r.Problems[0].Text, r.Name+": "), r.Problems[0].Health
		is.Says = words.Capitalize(is.Says)
	case inTheTree:
		is.Says, is.Health = words.Capitalize(nodeSummary(n)), n.Status.Health
	}
	return is
}

func (f *followed) update(u UpdateStatus) followedlayout.Update {
	is := followedlayout.Update{Title: product.Name + " is up to date", Short: "Up to date", Says: "Version " + u.Current, Looked: "Not looked yet", New: u.Note != ""}
	switch {
	case u.Note != "":
		is.Title, is.Short, is.Says = product.Name+" "+u.Note, u.Note, "This is "+u.Current
	case u.Development:
		is.Title, is.Short = "A development build", "A development build"
	case u.Latest == "":
		is.Title, is.Short = product.Name+" "+u.Current, u.Current
	}
	if u.CheckedAt != nil {
		is.Looked = "Last looked: " + words.Uncapitalize(words.When(*u.CheckedAt, f.now))
	}
	return is
}

func usageSeen(u UsageReport) followedlayout.Usage {
	if u.TitleInBody {
		return followedlayout.Usage{Short: "No limit", Says: u.Title}
	}
	is, most := followedlayout.Usage{Short: "Not known", Says: "Not read yet"}, -1.0
	for _, w := range u.Windows {
		limit := followedlayout.Limit{Used: w.Text, Of: w.Label, Says: w.Caption}
		switch {
		case w.UsedPercent != nil:
			limit.Share = *w.UsedPercent / 100
		case w.SpentUSD != nil && w.BudgetUSD != nil && *w.BudgetUSD > 0:
			limit.Share = *w.SpentUSD / *w.BudgetUSD
		}
		if is.Limits = append(is.Limits, limit); limit.Share > most {
			is.Short, most = w.Text+", "+w.Name, limit.Share
		}
	}
	return is
}

func nameOf(n runstatus.Node) string { return cmp.Or(n.Name, drawnKind(n).Title) }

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

const evenMilliseconds = 10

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

func saidRank(part string) int {
	if at := slices.Index(firstSaid, part); at >= 0 {
		return at
	}
	return len(firstSaid)
}
