package web

import "github.com/BorysSerbyn/autonomator/relay/internal/wire"

type loopsDrawn struct {
	TextSize, NameSize float64
	Outside            []outsideDrawn
	Each               []loopDrawn
	Words              []wordsDrawn
	Key                []graphKind
}

type outsideDrawn struct {
	wire.RunStatusOutside
	HatchWidth float64
}

type loopDrawn struct {
	Open  bool
	Frame *wire.RunStatusFrame
	Lines []lineDrawn
	Nodes []graphNode
	End   *wire.RunStatusEnd
}

type lineDrawn struct {
	Path                 string
	Arrow, Heavy, Dotted bool
}

type wordsDrawn struct {
	As    string
	Lines []wordsLine
	Icon  *wire.RunStatusIcon
}

type wordsLine struct {
	Text string
	X, Y float64
}

type graphKind struct{ Icon, Title string }

func loopsIn(core string, st wire.RunStatus) *loopsDrawn {
	l := st.Graph.Loops
	d := &loopsDrawn{TextSize: l.TextSize, NameSize: l.NameSize}
	say := func(as string, w *wire.RunStatusWords) {
		if w == nil {
			return
		}
		said := wordsDrawn{As: as, Icon: w.Icon}
		for i, text := range w.Lines {
			said.Lines = append(said.Lines, wordsLine{Text: text, X: w.X, Y: w.Y + float64(i)*l.LineHeight})
		}
		d.Words = append(d.Words, said)
	}
	for _, k := range l.Key {
		d.Key = append(d.Key, graphKind{iconOf(k.Icon), k.Title})
	}
	for _, o := range l.Outside {
		d.Outside = append(d.Outside, outsideDrawn{o, o.X + o.Width - o.Hatch})
		say("dim", &o.Words)
	}
	things := map[string]wire.RunStatusNode{}
	for _, n := range st.Nodes {
		things[n.Key] = n
	}
	for _, each := range l.Each {
		loop := loopDrawn{Open: each.Open, Frame: each.Frame, End: each.End}
		for _, line := range each.Lines {
			loop.Lines = append(loop.Lines, lineDrawn{curved(line.Points), line.Arrow, line.Heavy, line.Dotted})
		}
		for _, key := range each.Things {
			if n := things[key]; n.Drawn != nil {
				loop.Nodes = append(loop.Nodes, drawnNode(core, n, st.Graph.IconSize))
				say("name", n.Drawn.Name)
			}
		}
		for _, e := range each.Elements {
			loop.Nodes = append(loop.Nodes, drawnMark(core, e, l.ElementSize))
			say("", e.Name)
			say("dim", e.Wake)
		}
		if each.You != nil {
			you := drawnMark(core, *each.You, l.ElementSize)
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

func curved(points []wire.RunStatusLinePoint) string {
	path := ""
	for i, p := range points {
		step := "L"
		if i == 0 {
			step = "M"
		}
		if len(p.Bend) > 0 {
			step = "C"
		}
		for _, control := range p.Bend {
			step += at(control) + " "
		}
		path += step + at(p.RunStatusPoint)
	}
	return path
}
