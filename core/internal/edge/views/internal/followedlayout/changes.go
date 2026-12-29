package followedlayout

import (
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (d *drawn) toShow(asked runstatus.FollowedAsked) *Change {
	var last *Change
	for _, c := range d.Changes {
		reached, came := c.Through[asked.Graph]
		if c.Quiet || asked.Graph != "" && !came {
			continue
		}
		if c.Key == asked.Change {
			return c
		}
		if last == nil && (reached || asked.Graph == "") {
			last = c
		}
	}
	return last
}

func (d *drawn) causeOf(c *Change) *Change {
	return d.changeWhere(func(is *Change) bool { return c != nil && is.Key == c.Because })
}

func (d *drawn) causedBy(c *Change) *Change {
	return d.changeWhere(func(is *Change) bool { return c != nil && is.Because == c.Key })
}

func (d *drawn) changeWhere(is func(*Change) bool) *Change {
	if at := slices.IndexFunc(d.Changes, is); at >= 0 {
		return d.Changes[at]
	}
	return nil
}

func (l *layout) to(word string) runstatus.FollowedAsked {
	o := l.opened
	if l.shown != nil && !l.shown.Through[word] {
		for _, c := range []*Change{l.causeOf(l.shown), l.causedBy(l.shown)} {
			if c != nil && c.Through[word] {
				o.change = c.Key
			}
		}
	}
	return o.to(word)
}

func (d *drawn) lately() *Change {
	if len(d.Changes) > 0 && d.Changes[0].Quiet {
		return d.Changes[0]
	}
	return nil
}

func (l *layout) shownAs(c *Change) *runstatus.FollowedShown {
	if c == nil {
		return nil
	}
	here, fresh, all := 0, 0, len(l.Each)
	led := l.end(l.word).Led
	for _, e := range l.Each {
		if is, ran := c.Ran[e.Name]; ran && (l.word == "" || led[e.Name]) {
			if here++; is.New {
				fresh++
			}
		}
	}
	is := &runstatus.FollowedShown{Key: c.Key, At: c.At, Name: c.Name, What: c.What, Changed: "Changed: " + c.What, Reached: "It changed", Play: l.played(c).play()}
	if fresh > 0 {
		is.New = fmt.Sprintf("%d worked out something new and passed it on", fresh)
	}
	if same := here - fresh; same > 0 {
		is.Same = fmt.Sprintf("%d got the same as before and passed nothing on", same)
	}
	is.Took = fmt.Sprintf("%d of %d evaluators ran", len(c.Ran), all)
	if here < len(c.Ran) {
		is.Took += fmt.Sprintf(", %d of them here", here)
	}
	is.Took += ", in " + c.Took
	for _, g := range graphs[1:] {
		if c.Through[g.word] {
			seen := l.opened
			seen.change = c.Key
			is.Ends = append(is.Ends, runstatus.FollowedReached{Title: g.title, Here: g.word == l.word, Press: seen.to(g.word)})
		}
	}
	switch len(is.Ends) {
	case 0:
		is.Reached = "It changed nothing you see"
	case len(l.Ends):
		is.Reached, is.Ends = "It changed all of them", nil
	}
	return is
}

func (l *layout) latest() runstatus.FollowedChanges {
	is := runstatus.FollowedChanges{Title: "Latest changes", Latest: "Latest", Each: []runstatus.FollowedChange{}}
	if l.word != "" {
		is.Title += " to " + graphOf(l.word).title
	}
	listed, others := 0, 0
	for _, c := range l.Changes {
		if c.Quiet {
			continue
		}
		change := runstatus.FollowedChange{Key: c.Key, At: c.At, Name: c.Name, What: c.What, Graphs: cameInto(c, func(string) int { return 0 }), Press: l.opened.seen(c.Key)}
		switch reached, came := c.Through[l.word]; {
		case reached || l.word == "":
			change.Here = "reached"
			listed++
		case came:
			change.Here = "same"
			others++
		}
		is.Each = append(is.Each, change)
	}
	if listed > 1 {
		is.Latest = fmt.Sprintf("Latest %d", listed)
	}
	if listed == 0 {
		is.None = "None since the app started"
	}
	if others > 0 {
		more := ""
		if listed > 0 {
			more = " more"
		}
		is.Others, is.Fewer = fmt.Sprintf("%d%s came in, and changed nothing here", others, more), "Only what changed it"
	}
	return is
}

func (l *layout) legend() (all []runstatus.FollowedGraph) {
	for _, g := range graphs {
		is := runstatus.FollowedGraph{GraphKind: runstatus.GraphKind{Title: g.title, Icon: g.icon}, Word: g.word, Says: l.says(g.word), Here: g.word == l.word, Press: l.to(g.word)}
		if end := l.end(g.word); g.word == graphs[1].word && end.Shows != nil {
			is.Health = end.Shows.Health
		}
		all = append(all, is)
	}
	return all
}

func Known(word string) bool {
	return slices.ContainsFunc(graphs, func(g graph) bool { return g.word == word })
}
