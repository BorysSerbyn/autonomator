package ui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"

	"golang.org/x/image/vector"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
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
	shown := make([]point, len(convex))
	for i, c := range convex {
		c = point{p.origin.x + c.x*p.scale, p.origin.y + c.y*p.scale}
		shown[i], low, high = c, lowest(low, c), highest(high, c)
	}
	size := p.to.Bounds().Size()
	right, bottom := float64(size.X), float64(size.Y)
	if low.x < 0 || low.y < 0 || high.x > right || high.y > bottom {
		if high.x <= 0 || high.y <= 0 || low.x >= right || low.y >= bottom {
			return
		}
		shown = cutTo(shown, 0, 0, right, bottom)
		low, high = highest(low, point{}), lowest(high, point{right, bottom})
	}
	p.low, p.high = lowest(p.low, low), highest(p.high, high)
	p.polygons = append(p.polygons, shown)
}

func lowest(a, b point) point { return point{min(a.x, b.x), min(a.y, b.y)} }

func highest(a, b point) point { return point{max(a.x, b.x), max(a.y, b.y)} }

func (p *painter) fill(c color.Color, alpha float64) {
	defer p.none()
	alpha *= p.alpha
	if len(p.polygons) == 0 || alpha <= 0 {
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
	r, g, b, a := seeThrough(c, alpha).RGBA()
	for y := range at.Dy() {
		row := p.to.Pix[p.to.PixOffset(at.Min.X, at.Min.Y+y):]
		for x, covered := range mask.Pix[y*mask.Stride : (y+1)*mask.Stride] {
			if covered == 0 {
				continue
			}
			on, share := row[4*x:4*x+4:4*x+4], uint32(covered)*257
			left := 0xffff - a*share/0xffff
			for i, c := range [4]uint32{r, g, b, a} {
				on[i] = uint8((c*share/0xffff + uint32(on[i])*257*left/0xffff) >> 8)
			}
		}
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

const curvePieces = 14

func routed(points []contract.RunStatusLinePoint) route {
	r := route{at: []point{{points[0].X, points[0].Y}}, far: []float64{0}}
	for _, p := range points[1:] {
		from := r.at[len(r.at)-1]
		if len(p.Bend) == 2 {
			for i := 1; i < curvePieces; i++ {
				t := float64(i) / curvePieces
				u := 1 - t
				on := func(from, a, b, to float64) float64 { return u*u*u*from + 3*u*u*t*a + 3*u*t*t*b + t*t*t*to }
				r.at = append(r.at, point{on(from.x, p.Bend[0].X, p.Bend[1].X, p.X), on(from.y, p.Bend[0].Y, p.Bend[1].Y, p.Y)})
			}
		}
		r.at = append(r.at, point{p.X, p.Y})
	}
	for i := 1; i < len(r.at); i++ {
		r.far = append(r.far, r.far[i-1]+math.Hypot(r.at[i].x-r.at[i-1].x, r.at[i].y-r.at[i-1].y))
	}
	return r
}

func (r route) length() float64 { return r.far[len(r.far)-1] }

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
