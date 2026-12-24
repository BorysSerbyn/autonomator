package looplayout_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/looplayout"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type box struct {
	what                     string
	left, right, top, bottom float64
}

func around(what string, x, y, width, height float64) box {
	return box{what, x - width/2, x + width/2, y - height/2, y + height/2}
}

func (a box) meets(b box) bool {
	return a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom
}

func along(what string, line runstatus.Line) (on []box) {
	for i, p := range line.Points[1:] {
		from, bend := line.Points[i].Point, p.Bend
		if len(bend) == 0 {
			bend = []runstatus.Point{from, p.Point}
		}
		for t := 0.0; t <= 1; t += 0.01 {
			b0, b1, b2, b3 := (1-t)*(1-t)*(1-t), 3*(1-t)*(1-t)*t, 3*(1-t)*t*t, t*t*t
			on = append(on, around(what, b0*from.X+b1*bend[0].X+b2*bend[1].X+b3*p.X, b0*from.Y+b1*bend[0].Y+b2*bend[1].Y+b3*p.Y, 1, 1))
		}
	}
	return on
}

func randomLoops(r *rand.Rand) []*looplayout.Loop {
	pick := func(texts ...string) string { return texts[r.IntN(len(texts))] }
	loops := make([]*looplayout.Loop, 1+r.IntN(10))
	for i := range loops {
		loops[i] = &looplayout.Loop{}
		for j := range 1 + r.IntN(3)*r.IntN(8) {
			loops[i].Things = append(loops[i].Things, looplayout.Thing{Key: fmt.Sprintf("thing-%d-%d", i, j), Name: pick("cal", "backup", "the-computer-with-the-longest-name")})
		}
	}
	for i, l := range loops {
		for _, into := range []*[]*looplayout.Element{&l.Sensors, &l.Controllers, &l.Actuators} {
			for range r.IntN(4) {
				e := &looplayout.Element{Does: pick("check it", "delete the state files of what's gone once it's long gone", "keep the-computer-with-the-longest-name open"),
					When: pick("every 1 h", "follow the-computer-with-the-longest-name", "its file is taken in"), Icon: "clock", ByItself: r.IntN(4) == 0}
				if from := r.IntN(len(loops)); !e.ByItself && from < i && r.IntN(3) == 0 {
					e.WokenFrom = []*looplayout.Loop{loops[from]}
				}
				*into = append(*into, e)
			}
		}
		if to := r.IntN(len(loops)); to > i && r.IntN(3) == 0 {
			l.Tells = []*looplayout.Loop{loops[to]}
		}
		switch {
		case r.IntN(2) == 0:
			l.You = &runstatus.Drawn{}
		case len(l.Actuators) == 0:
			l.WhyOpen = "no actuator, no verdict"
		}
	}
	r.Shuffle(len(loops), func(i, j int) { loops[i], loops[j] = loops[j], loops[i] })
	return loops
}

func TestWhateverTheLoopsAreNothingRunsIntoAnythingOrOutOfTheDrawing(t *testing.T) {
	const letterWidth = 0.5
	for seed := range uint64(150) {
		d := looplayout.Draw(randomLoops(rand.New(rand.NewPCG(seed, 0))), "outside")
		var circles, texts, lines []box
		says := func(w *runstatus.Words, size float64) {
			for i := range w.Lines {
				texts = append(texts, around(w.Lines[i], w.X, w.Y+float64(i)*d.LineHeight, letterWidth*size*float64(len([]rune(w.Lines[i]))), size))
			}
		}
		at := map[string]float64{}
		for key, place := range d.At {
			at[key] = place.X
			circles = append(circles, around(key, place.X, place.Y, looplayout.ThingSize, looplayout.ThingSize))
			says(&place.Name, d.NameSize)
		}
		for _, l := range d.Each {
			for _, e := range l.Elements {
				circles = append(circles, around("an element of "+l.Things[0], e.X, e.Y, d.ElementSize, d.ElementSize))
				says(e.Name, d.TextSize)
				if e.Wake != nil {
					says(e.Wake, d.TextSize)
				}
			}
			if l.You != nil {
				circles = append(circles, around("me, of "+l.Things[0], l.You.X, l.You.Y, d.ElementSize, d.ElementSize))
			}
			if l.End != nil {
				circles = append(circles, around("the end of "+l.Things[0], l.End.X, l.End.Y, l.End.Size, l.End.Size))
				says(&l.End.Words, d.TextSize)
			}
			for _, line := range l.Lines {
				if line.To != "" && at[line.To] <= at[l.Things[0]] {
					t.Errorf("seed %d: the arrow from %s to %s goes backwards", seed, l.Things[0], line.To)
				}
				if line.To == "" {
					lines = append(lines, along("its line of "+l.Things[0], line)...)
				}
				for i, p := range line.Points {
					for _, on := range append(p.Bend, p.Point) {
						if on.X < 0 || on.Y < 0 || on.X > d.Width || on.Y > d.Height {
							t.Errorf("seed %d: a line of %s leaves the drawing at %+v", seed, l.Things[0], on)
						}
					}
					if i > 0 && p.Point == line.Points[i-1].Point {
						t.Errorf("seed %d: a line of %s stands still at %+v", seed, l.Things[0], p.Point)
					}
				}
			}
		}
		for _, boxes := range [][]box{circles, texts} {
			for i, a := range boxes {
				if a.left < 0 || a.top < 0 || a.right > d.Width || a.bottom > d.Height {
					t.Errorf("seed %d: %s is outside the drawing", seed, a.what)
				}
				for _, b := range boxes[i+1:] {
					if a.meets(b) {
						t.Errorf("seed %d: %s runs into %s", seed, a.what, b.what)
					}
				}
			}
		}
		for _, text := range texts {
			if i := slices.IndexFunc(lines, text.meets); i >= 0 {
				t.Errorf("seed %d: %s runs through %s", seed, lines[i].what, text.what)
			}
		}
		if t.Failed() {
			return
		}
	}
}
