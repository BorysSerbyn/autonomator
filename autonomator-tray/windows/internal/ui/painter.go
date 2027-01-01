package ui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"

	"golang.org/x/image/vector"
)

type point struct{ x, y float64 }

type painter struct {
	to        *image.RGBA
	origin    point
	scale     float64
	alpha     float64
	raster    vector.Rasterizer
	polygons  [][]point
	covered   []uint8
	low, high point
}

func newPainter(to *image.RGBA, origin point, scale float64) *painter {
	p := &painter{to: to, origin: origin, scale: scale, alpha: 1}
	p.none()
	return p
}

func (p *painter) none() {
	p.polygons, p.low, p.high = p.polygons[:0], point{math.Inf(1), math.Inf(1)}, point{math.Inf(-1), math.Inf(-1)}
}

func (p *painter) add(convex []point) {
	low, high := point{math.Inf(1), math.Inf(1)}, point{math.Inf(-1), math.Inf(-1)}
	for _, c := range convex {
		low, high = lowest(low, c), highest(high, c)
	}
	if p.misses(low, high) {
		return
	}
	low, high = p.placed(low), p.placed(high)
	shown := make([]point, len(convex))
	for i, c := range convex {
		shown[i] = p.placed(c)
	}
	size := p.to.Bounds().Size()
	right, bottom := float64(size.X), float64(size.Y)
	if low.x < 0 || low.y < 0 || high.x > right || high.y > bottom {
		shown = cutTo(shown, 0, 0, right, bottom)
		low, high = highest(low, point{}), lowest(high, point{right, bottom})
	}
	p.low, p.high = lowest(p.low, low), highest(p.high, high)
	p.polygons = append(p.polygons, shown)
}

func (p *painter) placed(c point) point {
	return point{p.origin.x + c.x*p.scale, p.origin.y + c.y*p.scale}
}

func (p *painter) misses(low, high point) bool {
	size := p.to.Bounds().Size()
	low, high = p.placed(low), p.placed(high)
	return high.x <= 0 || high.y <= 0 || low.x >= float64(size.X) || low.y >= float64(size.Y)
}

func lowest(a, b point) point { return point{min(a.x, b.x), min(a.y, b.y)} }

func highest(a, b point) point { return point{max(a.x, b.x), max(a.y, b.y)} }

func (p *painter) fill(c color.Color, alpha float64) {
	if alpha*p.alpha <= 0 {
		p.none()
		return
	}
	is := premultiplied(seeThrough(c, alpha*p.alpha))
	p.covers(func(on []uint8, covered []uint8, _, _ int) {
		for x, share := range covered {
			if share != 0 {
				is.over(on[4*x:4*x+4:4*x+4], uint32(share)*257)
			}
		}
	})
}

type colour [4]uint32

func premultiplied(c color.Color) colour {
	r, g, b, a := c.RGBA()
	return colour{r, g, b, a}
}

func (c *colour) over(on []uint8, share uint32) {
	left := 0xffff - c[3]*share/0xffff
	for i, of := range c {
		on[i] = uint8((of*share/0xffff + uint32(on[i])*257*left/0xffff) >> 8)
	}
}

type shade struct {
	from, to   color.NRGBA
	start, end point
}

const shadeSteps = 256

func (p *painter) fillShaded(s shade, alpha float64) {
	if s.from == s.to {
		p.fill(s.from, alpha)
		return
	}
	var steps [shadeSteps + 1]colour
	for i := range steps {
		steps[i] = premultiplied(seeThrough(blended(s.from, s.to, float64(i)/shadeSteps), alpha*p.alpha))
	}
	along := point{s.end.x - s.start.x, s.end.y - s.start.y}
	long := max((along.x*along.x+along.y*along.y)*p.scale, 0.001)
	p.covers(func(on []uint8, covered []uint8, left, y int) {
		at := point{(float64(left) + 0.5 - p.origin.x) - s.start.x*p.scale, (float64(y) + 0.5 - p.origin.y) - s.start.y*p.scale}
		step := along.x / long * shadeSteps
		t := (at.x*along.x + at.y*along.y) / long * shadeSteps
		for x, share := range covered {
			if share != 0 {
				steps[int(max(0, min(shadeSteps, t+float64(x)*step)))].over(on[4*x:4*x+4:4*x+4], uint32(share)*257)
			}
		}
	})
}

func blended(a, b color.NRGBA, share float64) color.NRGBA {
	mix := func(a, b uint8) uint8 { return uint8(math.Round(float64(a) + (float64(b)-float64(a))*share)) }
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: mix(a.A, b.A)}
}

func (p *painter) covers(row func(on, covered []uint8, left, y int)) {
	defer p.none()
	if len(p.polygons) == 0 {
		return
	}
	at := image.Rect(int(math.Floor(p.low.x)), int(math.Floor(p.low.y)), int(math.Ceil(p.high.x)), int(math.Ceil(p.high.y))).Intersect(p.to.Bounds())
	if at.Empty() {
		return
	}
	p.raster.Reset(at.Dx(), at.Dy())
	p.raster.DrawOp = draw.Src
	put := func(c point) (float32, float32) {
		return float32(c.x - float64(at.Min.X)), float32(c.y - float64(at.Min.Y))
	}
	for _, polygon := range p.polygons {
		if len(polygon) < 3 {
			continue
		}
		p.raster.MoveTo(put(polygon[0]))
		for _, c := range polygon[1:] {
			p.raster.LineTo(put(c))
		}
		p.raster.ClosePath()
	}
	if size := at.Dx() * at.Dy(); len(p.covered) < size {
		p.covered = make([]uint8, size)
	}
	mask := &image.Alpha{Pix: p.covered[:at.Dx()*at.Dy()], Stride: at.Dx(), Rect: image.Rect(0, 0, at.Dx(), at.Dy())}
	p.raster.Draw(mask, mask.Rect, image.Opaque, image.Point{})
	for y := range at.Dy() {
		row(p.to.Pix[p.to.PixOffset(at.Min.X, at.Min.Y+y):], mask.Pix[y*mask.Stride:(y+1)*mask.Stride], at.Min.X, at.Min.Y+y)
	}
}

func seeThrough(c color.Color, alpha float64) color.NRGBA {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	n.A = uint8(math.Round(float64(n.A) * alpha))
	return n
}

func (p *painter) shape(s []point, c color.Color, alpha float64) {
	p.add(s)
	p.fill(c, alpha)
}

func (p *painter) ring(shape func(more float64) []point, width float64, c color.Color, alpha float64) {
	p.add(shape(width / 2))
	inner := shape(-width / 2)
	slices.Reverse(inner)
	p.add(inner)
	p.fill(c, alpha)
}

func (p *painter) line(at []point, width float64, c color.Color, alpha float64) {
	for i := 1; i < len(at); i++ {
		a, b := at[i-1], at[i]
		length := math.Hypot(b.x-a.x, b.y-a.y)
		if length == 0 {
			continue
		}
		x, y := (b.x-a.x)/length*width/2, (b.y-a.y)/length*width/2
		p.add([]point{{a.x + y, a.y - x}, {b.x + y, b.y - x}, {b.x - y, b.y + x}, {a.x - y, a.y + x}})
	}
	p.fill(c, alpha)
}

func (p *painter) dashed(r route, width, on, off float64, c color.Color, alpha float64) {
	for from := 0.0; from < r.length(); from += on + off {
		p.line(r.between(from, min(from+on, r.length())), width, c, alpha)
	}
}

func cutTo(polygon []point, left, top, right, bottom float64) []point {
	for _, edge := range []func(point) float64{
		func(c point) float64 { return c.x - left }, func(c point) float64 { return right - c.x },
		func(c point) float64 { return c.y - top }, func(c point) float64 { return bottom - c.y },
	} {
		if !slices.ContainsFunc(polygon, func(c point) bool { return edge(c) < 0 }) {
			continue
		}
		var kept []point
		for i, b := range polygon {
			a := polygon[(i+len(polygon)-1)%len(polygon)]
			in, was := edge(b), edge(a)
			if in < 0 != (was < 0) {
				t := was / (was - in)
				kept = append(kept, point{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t})
			}
			if in >= 0 {
				kept = append(kept, b)
			}
		}
		polygon = kept
	}
	return polygon
}

const cornerPieces = 10

func rounded(x, y, width, height, radius float64) []point {
	radius = max(min(radius, width/2, height/2), 0)
	var at []point
	for corner, c := range []point{{x + width - radius, y + radius}, {x + width - radius, y + height - radius}, {x + radius, y + height - radius}, {x + radius, y + radius}} {
		for i := range cornerPieces + 1 {
			angle := (float64(corner-1) + float64(i)/cornerPieces) * math.Pi / 2
			at = append(at, point{c.x + radius*math.Cos(angle), c.y + radius*math.Sin(angle)})
		}
	}
	return at
}

func disc(x, y, radius float64) []point {
	return rounded(x-radius, y-radius, 2*radius, 2*radius, radius)
}

type route struct {
	at  []point
	far []float64
}

func routeOf(at []point) route {
	r := route{at: at, far: []float64{0}}
	for i := 1; i < len(at); i++ {
		r.far = append(r.far, r.far[i-1]+math.Hypot(at[i].x-at[i-1].x, at[i].y-at[i-1].y))
	}
	return r
}

func (r route) length() float64 { return r.far[len(r.far)-1] }

func closed(at []point) route { return routeOf(append(at, at[0])) }

func (r route) along(distance float64) point {
	i := min(max(slices.IndexFunc(r.far, func(d float64) bool { return d >= distance }), 1), len(r.at)-1)
	a, b := r.at[i-1], r.at[i]
	t := (distance - r.far[i-1]) / max(r.far[i]-r.far[i-1], 0.001)
	return point{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t}
}

func (r route) between(from, to float64) []point {
	at := []point{r.along(from)}
	for i, d := range r.far {
		if d > from && d < to {
			at = append(at, r.at[i])
		}
	}
	return append(at, r.along(to))
}

const sharpTurn = 0.3

func (p *painter) stroke(at []point, width float64) {
	var distinct []point
	for _, c := range at {
		if len(distinct) == 0 || math.Hypot(c.x-distinct[len(distinct)-1].x, c.y-distinct[len(distinct)-1].y) > 0.001 {
			distinct = append(distinct, c)
		}
	}
	if at = distinct; len(at) < 2 {
		return
	}
	half := width / 2
	angle := func(i int) float64 { return math.Atan2(at[i+1].y-at[i].y, at[i+1].x-at[i].x) }
	beside := func(c point, angle, by float64) point {
		return point{c.x + by*math.Cos(angle), c.y + by*math.Sin(angle)}
	}
	sector := func(c point, from, to float64) {
		pieces := max(1, int(math.Ceil(math.Abs(to-from)/(math.Pi/2)*cornerPieces)))
		wedge := []point{c}
		for i := range pieces + 1 {
			wedge = append(wedge, beside(c, from+(to-from)*float64(i)/float64(pieces), half))
		}
		p.add(wedge)
	}
	last := len(at) - 2
	sector(at[0], angle(0)+math.Pi/2, angle(0)+3*math.Pi/2)
	sector(at[last+1], angle(last)-math.Pi/2, angle(last)+math.Pi/2)
	starts, reach := angle(0), 1.0
	for i := 0; i <= last; i++ {
		ends, after, further := angle(i), angle(i), 1.0
		if i < last {
			if turn := math.Remainder(angle(i+1)-ends, 2*math.Pi); math.Abs(turn) < sharpTurn {
				further = 1 / math.Cos(turn/2)
				after = ends + turn/2
				ends = after
			} else {
				after = angle(i + 1)
				if turn > 0 {
					sector(at[i+1], ends-math.Pi/2, ends-math.Pi/2+turn)
				} else {
					sector(at[i+1], ends+math.Pi/2+turn, ends+math.Pi/2)
				}
			}
		}
		left, right := -math.Pi/2, math.Pi/2
		p.add([]point{beside(at[i], starts+left, half*reach), beside(at[i+1], ends+left, half*further), beside(at[i+1], ends+right, half*further), beside(at[i], starts+right, half*reach)})
		starts, reach = after, further
	}
}
