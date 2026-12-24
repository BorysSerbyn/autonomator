package web

import "github.com/BorysSerbyn/autonomator/relay/internal/wire"

type loopsDrawn struct {
	TextSize, NameSize float64
	Outside            []wire.RunStatusOutside
	Each               []loopDrawn
	Words              []wordsDrawn
	Key                []graphKind
}

type loopDrawn struct {
	Open  bool
	Frame *wire.RunStatusFrame
	Lines []lineDrawn
	Nodes []graphNode
	End   *wire.RunStatusEnd
}

type lineDrawn struct {
	Path          string
	Arrow, Dotted bool
}

type wordsDrawn struct {
	As    string
	Lines []wordsLine
	Icon  *graphIcon
}

type wordsLine struct {
	Text string
	X, Y float64
}

type graphIcon struct {
	Name string
	X, Y float64
}

type graphKind struct{ Icon, Title string }

func loopsIn(core string, st wire.RunStatus) *loopsDrawn {
	l := st.Graph.Loops
	d := &loopsDrawn{TextSize: l.TextSize, NameSize: l.NameSize, Outside: l.Outside}
	say := func(as string, w *wire.RunStatusWords) {
		if w == nil {
			return
		}
		said := wordsDrawn{As: as}
		for i, text := range w.Lines {
			said.Lines = append(said.Lines, wordsLine{Text: text, X: w.X, Y: w.Y + float64(i)*l.LineHeight})
		}
		if w.Icon != nil {
			said.Icon = &graphIcon{Name: iconOf(w.Icon.Name), X: w.Icon.X, Y: w.Icon.Y}
		}
		d.Words = append(d.Words, said)
	}
	for _, k := range l.Key {
		d.Key = append(d.Key, graphKind{iconOf(k.Icon), k.Title})
	}
	for _, o := range l.Outside {
		say("dim", &o.Words)
	}
	things := map[string]wire.RunStatusNode{}
	for _, n := range st.Nodes {
		things[n.Key] = n
	}
	for _, each := range l.Each {
		loop := loopDrawn{Open: each.Open, Frame: each.Frame, End: each.End}
		for _, line := range each.Lines {
			loop.Lines = append(loop.Lines, lineDrawn{route(line.Points), line.Arrow, line.Dotted})
		}
		for _, a := range each.Arrows {
			loop.Lines = append(loop.Lines, lineDrawn{Path: route(a.Points), Arrow: true})
		}
		for _, key := range each.Things {
			if n := things[key]; n.Drawn != nil {
				loop.Nodes = append(loop.Nodes, drawnNode(core, n, st.Graph.IconSize))
				say("name", n.Drawn.Name)
			}
		}
		mark := func(m wire.RunStatusMark) graphNode {
			return graphNode{Key: each.Things[0] + " " + m.Label, Icon: iconOf(m.Icon), Label: m.Label, Summary: m.Summary, X: m.X, Y: m.Y, Size: l.ElementSize}
		}
		for _, m := range each.Elements {
			loop.Nodes = append(loop.Nodes, mark(m))
			say("", m.Name)
			say("dim", m.Wake)
		}
		if each.You != nil {
			you := mark(*each.You)
			you.Bare = true
			loop.Nodes = append(loop.Nodes, you)
		}
		if each.End != nil {
			say("bold", &each.End.Words)
		}
		d.Each = append(d.Each, loop)
	}
	return d
}
