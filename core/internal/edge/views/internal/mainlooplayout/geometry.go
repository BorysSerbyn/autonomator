package mainlooplayout

import "math"

type spot struct{ x, y float64 }

func (a spot) plus(b spot) spot               { return spot{a.x + b.x, a.y + b.y} }
func (a spot) minus(b spot) spot              { return spot{a.x - b.x, a.y - b.y} }
func (a spot) times(k float64) spot           { return spot{a.x * k, a.y * k} }
func (a spot) towards(b spot, t float64) spot { return a.plus(b.minus(a).times(t)) }
func (a spot) length() float64                { return math.Hypot(a.x, a.y) }
func (a spot) angle() float64                 { return math.Atan2(a.y, a.x) }

func (a spot) dot(b spot) float64 { return a.x*b.x + a.y*b.y }

func pointing(angle, length float64) spot {
	return spot{length * math.Cos(angle), length * math.Sin(angle)}
}

func between(a, b, t float64) float64 { return a + (b-a)*t }

func clamped(a, b, t float64) float64 { return between(a, b, max(0, min(1, t))) }

func halfTurn(angle float64) float64 { return math.Atan2(math.Sin(angle), math.Cos(angle)) }

type curve [4]spot

func straight(a, b spot) curve { return curve{a, a.towards(b, 1./3), a.towards(b, 2./3), b} }

func bent(a, corner, b spot) curve {
	return curve{a, a.towards(corner, 2./3), b.towards(corner, 2./3), b}
}

func (c curve) at(t float64) spot {
	a, b, d := c[0].towards(c[1], t), c[1].towards(c[2], t), c[2].towards(c[3], t)
	return a.towards(b, t).towards(b.towards(d, t), t)
}

type circle struct {
	centre spot
	radius float64
}

func (c circle) at(angle float64) spot { return c.centre.plus(pointing(angle, c.radius)) }

func (c circle) arc(from, to float64) curve {
	a, b, reach := c.at(from), c.at(to), 4./3*math.Tan((to-from)/4)*c.radius
	return curve{a, a.plus(pointing(from+math.Pi/2, reach)), b.minus(pointing(to+math.Pi/2, reach)), b}
}

func (c circle) angles(from, to spot, way float64) (start, end float64) {
	start, end = from.minus(c.centre).angle(), to.minus(c.centre).angle()
	for (end-start)*way <= 0 {
		end += way * 2 * math.Pi
	}
	return start, end
}

const arcStep = 0.004

func (c circle) arcBetween(from, to part, way, gap float64) curve {
	start, end := c.angles(from.at, to.at, way)
	for from.covers(c.at(start), gap) {
		start += way * arcStep
	}
	for to.covers(c.at(end), gap+2) {
		end -= way * arcStep
	}
	return c.arc(start, end)
}

type window struct{ from, to float64 }

func (w window) share(p float64) float64 { return max(0, min(1, (p-w.from)/(w.to-w.from))) }
func (w window) eased(p float64) float64 { return eased(w.share(p)) }

func eased(t float64) float64 { return t * t * t * (10 - 15*t + 6*t*t) }
