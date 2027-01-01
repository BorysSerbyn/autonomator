package ui

import (
	_ "embed"
	"image"
	"image/color"
	"math"
	"runtime"
	"slices"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/software"
	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var mainLoopPalettes = map[fyne.ThemeVariant]map[string]color.NRGBA{
	theme.VariantLight: {
		"state": rgb(0x0A8FC0), "dispatcher": rgb(0x1F7CF2), "outside": rgb(0x4F5CF0), "writer": rgb(0x7C4DF0), "middle": rgb(0x4B52E0),
		"statePale": rgb(0xC9ECF8), "dispatcherPale": rgb(0xCFE3FD), "outsidePale": rgb(0xD9DCFD), "writerPale": rgb(0xE4DAFD), "middlePale": rgb(0xE8E9FD),
		"stateVeil": rgb(0x9DE3F9), "dispatcherVeil": rgb(0xA9D1FF), "outsideVeil": rgb(0xBDC3FF), "writerVeil": rgb(0xD3BFFF), "middleVeil": rgb(0xDBDDFF),
		"page": rgb(0xF5F5F7), "paper": rgb(0xFFFFFF), "line": rgb(0xC4C4CA), "text": rgb(0x1D1D1F), "second": rgb(0x6E6E73), "onMiddle": rgb(0xFFFFFF), "onMiddleSoft": rgba(0xFFFFFF, 0x33), "button": rgba(0x000000, 0x0f),
		"green": rgb(0xC4ECCE), "yellow": rgb(0xF7E6A1), "red": rgb(0xF9CDCA), "grey": rgb(0xD9D9DE),
	},
	theme.VariantDark: {
		"state": rgb(0x3CC4F0), "dispatcher": rgb(0x55A2FF), "outside": rgb(0x868FFF), "writer": rgb(0xAB8BFF), "middle": rgb(0x7D83FF),
		"statePale": rgb(0x173E4D), "dispatcherPale": rgb(0x1A3458), "outsidePale": rgb(0x2A2D5C), "writerPale": rgb(0x3A2D5E), "middlePale": rgb(0x2B2D52),
		"stateVeil": rgb(0x0F5D79), "dispatcherVeil": rgb(0x15498F), "outsideVeil": rgb(0x353B97), "writerVeil": rgb(0x553B9B), "middleVeil": rgb(0x373B83),
		"page": rgb(0x1F1F21), "paper": rgb(0x2A2A2D), "line": rgb(0x515157), "text": rgb(0xECECF0), "second": rgb(0xA1A1A6), "onMiddle": rgb(0xFFFFFF), "onMiddleSoft": rgba(0xFFFFFF, 0x33), "button": rgba(0xFFFFFF, 0x17),
		"green": rgb(0x22502F), "yellow": rgb(0x57491A), "red": rgb(0x612D2D), "grey": rgb(0x46464B),
	},
}

func mainLoopColours() map[string]color.NRGBA {
	return mainLoopPalettes[fyne.CurrentApp().Settings().ThemeVariant()]
}

const (
	stripHeight  = 48
	curvePieces  = 24
	veilAlpha    = 0.5
	outlineWidth = 1.2
	tipScale     = 1.3
	tipOutline   = 1.3
)

type mainLoopPicture struct {
	is      *contract.RunStatusMainLoop
	colours map[string]color.NRGBA
	at      float64
	origin  point
	stamps  map[int]*stamp
	scale   float64
	painted *image.RGBA
	veils   sync.Pool
}

func (m *mainLoopPicture) now(track []float64) float64 {
	if len(track) < 2 {
		return slices.Concat(track, []float64{0})[0]
	}
	at := m.at * float64(len(track)-1)
	i := min(int(at), len(track)-2)
	return track[i] + (track[i+1]-track[i])*(at-float64(i))
}

func (m *mainLoopPicture) spot(p contract.RunStatusMainLoopPoint) point {
	return point{m.now(p.X), m.now(p.Y)}
}

func (m *mainLoopPicture) paint(width, height int, scale float64) *image.RGBA {
	if m.painted == nil || m.painted.Rect.Dx() != width || m.painted.Rect.Dy() != height {
		m.painted = image.NewRGBA(image.Rect(0, 0, width, height))
	}
	if m.scale != scale {
		m.stamps, m.scale = m.stamped(scale), scale
	}
	lines := m.lines()
	strips := make(chan int)
	var done sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 8) {
		done.Go(func() {
			for top := range strips {
				m.paintStrip(m.painted, image.Rect(0, top, width, min(top+stripHeight, height)), lines)
			}
		})
	}
	for top := 0; top < height; top += stripHeight {
		strips <- top
	}
	close(strips)
	done.Wait()
	return m.painted
}

type mainLoopLine struct {
	contract.RunStatusMainLoopLine
	at    []point
	shade shade
	alpha float64
}

type mainLoopLines struct{ tints, bands, arrows []mainLoopLine }

func (m *mainLoopPicture) lines() mainLoopLines {
	all := func(lines []contract.RunStatusMainLoopLine) (now []mainLoopLine) {
		for _, l := range lines {
			if alpha := m.now(l.Opacity); alpha > 0 {
				now = append(now, mainLoopLine{l, m.route(l.Path), m.shade(l), alpha})
			}
		}
		return now
	}
	return mainLoopLines{all(m.is.Tints), all(m.is.Bands), all(m.is.Arrows)}
}

func (m *mainLoopPicture) route(path []contract.RunStatusMainLoopPoint) []point {
	at := []point{m.spot(path[0])}
	for i := 1; i+2 < len(path); i += 3 {
		a, b, c, d := at[len(at)-1], m.spot(path[i]), m.spot(path[i+1]), m.spot(path[i+2])
		if isStraight(a, b, c, d) {
			at = append(at, d)
			continue
		}
		for n := 1; n <= curvePieces; n++ {
			t := float64(n) / curvePieces
			at = append(at, mixed(mixed(mixed(a, b, t), mixed(b, c, t), t), mixed(mixed(b, c, t), mixed(c, d, t), t), t))
		}
	}
	return at
}

const straightEnough = 0.05

func isStraight(a, b, c, d point) bool {
	long := max(math.Hypot(d.x-a.x, d.y-a.y), 0.001)
	off := func(p point) float64 { return math.Abs((p.x-a.x)*(d.y-a.y)-(p.y-a.y)*(d.x-a.x)) / long }
	return off(b) < straightEnough && off(c) < straightEnough
}

func (m *mainLoopPicture) shade(l contract.RunStatusMainLoopLine) shade {
	from, to := m.colours[l.From], m.colours[l.To]
	return shade{blended(from, to, m.now(l.Starts)), blended(from, to, m.now(l.Ends)), m.spot(l.Along[0]), m.spot(l.Along[1])}
}

func (m *mainLoopPicture) paintStrip(whole *image.RGBA, part image.Rectangle, lines mainLoopLines) {
	strip := &image.RGBA{Pix: whole.Pix[whole.PixOffset(0, part.Min.Y) : whole.PixOffset(0, part.Max.Y-1)+4*part.Dx()], Stride: whole.Stride, Rect: image.Rect(0, 0, part.Dx(), part.Dy())}
	clear(strip.Pix)
	origin := point{-m.origin.x * m.scale, -m.origin.y*m.scale - float64(part.Min.Y)}
	p := newPainter(strip, origin, m.scale)
	for _, l := range lines.tints {
		p.add(l.at)
		p.fillShaded(l.shade, l.alpha)
	}
	m.paintVeil(strip, origin, lines.bands)
	for _, l := range lines.arrows {
		width := m.now(l.Width)
		p.stroke(l.at, width)
		p.tip(l.at[len(l.at)-1], l.at[len(l.at)-2])
		if l.Both {
			p.tip(l.at[0], l.at[1])
		}
		p.fillShaded(l.shade, l.alpha)
	}
	for i, s := range m.is.Shapes {
		alpha := m.now(s.Opacity)
		if alpha <= 0 {
			continue
		}
		switch {
		case s.Box != nil:
			m.paintBox(p, s.Box, alpha)
		case s.Icon != nil:
			size := s.Icon.Size
			m.stamps[i].paint(p, point{m.now(s.Icon.X) - size/2, m.now(s.Icon.Y) - size/2}, 1, m.colours[s.Icon.Tone], alpha)
		case s.Text != nil:
			is, ratio := m.stamps[i], m.now(s.Text.Size)/largest(s.Text.Size)
			at := point{m.now(s.Text.X) - m.now(s.Text.Align)*is.width*ratio, m.now(s.Text.Y) - is.height*ratio/2}
			at.y += m.toWholePixels(p, s.Text, is)
			is.paint(p, at, ratio, m.colours[s.Text.Tone], alpha)
		}
	}
}

func (m *mainLoopPicture) toWholePixels(p *painter, t *contract.RunStatusMainLoopText, is *stamp) float64 {
	const settles = 0.04
	rest := mainLoopPicture{at: math.Round(m.at)}
	near := 1 - math.Abs(m.at-rest.at)/settles
	if near <= 0 {
		return 0
	}
	baseline := p.origin.y + (rest.now(t.Y)+(is.baseline-is.height/2)*rest.now(t.Size)/largest(t.Size))*p.scale
	return near * (math.Round(baseline) - baseline) / p.scale
}

func (m *mainLoopPicture) paintVeil(onto *image.RGBA, origin point, bands []mainLoopLine) {
	veil, _ := m.veils.Get().(*image.RGBA)
	if veil == nil || veil.Rect != onto.Rect {
		veil = image.NewRGBA(onto.Rect)
	}
	defer m.veils.Put(veil)
	clear(veil.Pix)
	p := newPainter(veil, origin, m.scale)
	for _, l := range bands {
		p.stroke(l.at, m.now(l.Width))
		p.fillShaded(l.shade, l.alpha)
	}
	const share = uint32(veilAlpha * 0x100)
	for y := range onto.Rect.Dy() {
		on, over := onto.Pix[y*onto.Stride:][:4*onto.Rect.Dx()], veil.Pix[y*veil.Stride:][:4*onto.Rect.Dx()]
		for x := 0; x < len(over); x += 4 {
			if over[x+3] == 0 {
				continue
			}
			left := 0xff00 - uint32(over[x+3])*share
			for i := range 4 {
				on[x+i] = uint8((uint32(over[x+i])*share + uint32(on[x+i])*left/0xff + 0x80) >> 8)
			}
		}
	}
}

func (p *painter) tip(at, from point) {
	angle := math.Atan2(at.y-from.y, at.x-from.x)
	sin, cos := math.Sincos(angle)
	var tip []point
	for _, c := range []point{{1.5, 1}, {9, 5}, {1.5, 9}, {3.2, 5}} {
		x, y := (c.x-6.5)*tipScale, (c.y-5)*tipScale
		tip = append(tip, point{at.x + x*cos - y*sin, at.y + x*sin + y*cos})
	}
	p.add(tip)
	p.stroke(append(tip, tip[0]), tipOutline)
}

func (m *mainLoopPicture) paintBox(p *painter, b *contract.RunStatusMainLoopBox, alpha float64) {
	x, y, width, height, radius := m.now(b.X), m.now(b.Y), m.now(b.Width), m.now(b.Height), m.now(b.Radius)
	if p.misses(point{x - width/2 - outlineWidth, y - height/2 - outlineWidth}, point{x + width/2 + outlineWidth, y + height/2 + outlineWidth}) {
		return
	}
	grown := func(more float64) []point {
		return rounded(x-width/2-more, y-height/2-more, width+2*more, height+2*more, radius+more)
	}
	p.shape(grown(0), m.colours[b.Tone], alpha)
	if b.Outline != "" {
		p.ring(grown, outlineWidth, m.colours[b.Outline], alpha)
	}
}

func largest(track []float64) float64 { return slices.Max(track) }

const finer = 4

type stamp struct {
	width, height, baseline float64
	across, down            int
	sums                    []uint32
}

func (m *mainLoopPicture) stamped(scale float64) map[int]*stamp {
	stamps := map[int]*stamp{}
	for i, s := range m.is.Shapes {
		switch {
		case s.Icon != nil:
			icon := canvas.NewImageFromResource(theme.NewColoredResource(mainLoopIcon(s.Icon.Name), theme.ColorNameForeground))
			stamps[i] = stampOf(icon, fyne.NewSquareSize(float32(s.Icon.Size*scale*finer)), scale)
		case s.Text != nil:
			text := written(s.Text)
			text.TextSize *= float32(scale * finer)
			size, baseline := fyne.CurrentApp().Driver().RenderedTextSize(text.Text, text.TextSize, text.TextStyle, text.FontSource)
			stamps[i] = stampOf(text, size, scale)
			stamps[i].baseline = float64(baseline) / (scale * finer)
		}
	}
	return stamps
}

func mainLoopIcon(name string) fyne.Resource {
	if name == "bell" {
		return outlinedBellIcon
	}
	return NamedIcon(name)
}

func written(t *contract.RunStatusMainLoopText) *canvas.Text {
	size := float32(largest(t.Size))
	if t.Bold {
		return semibold(t.Text, size)
	}
	return &canvas.Text{Text: t.Text, TextSize: size, Color: color.White}
}

//go:embed font/NotoSans-SemiBold.ttf
var semiboldFont []byte

var semiboldSource = fyne.NewStaticResource("NotoSans-SemiBold.ttf", semiboldFont)

func semibold(text string, size float32) *canvas.Text {
	return &canvas.Text{Text: text, TextSize: size, Color: color.White, FontSource: semiboldSource}
}

func stampOf(o fyne.CanvasObject, size fyne.Size, scale float64) *stamp {
	c := software.NewTransparentCanvas()
	c.SetPadded(false)
	c.SetScale(1)
	c.SetContent(o)
	c.Resize(size)
	drawn := c.Capture()
	across, down := drawn.Bounds().Dx(), drawn.Bounds().Dy()
	each := scale * finer
	s := &stamp{width: float64(size.Width) / each, height: float64(size.Height) / each, across: across, down: down, sums: make([]uint32, (across+1)*(down+1))}
	for y := range down {
		row := uint32(0)
		for x := range across {
			_, _, _, a := drawn.At(x, y).RGBA()
			row += a >> 8
			s.sums[(y+1)*(across+1)+x+1] = s.sums[y*(across+1)+x+1] + row
		}
	}
	return s
}

func (s *stamp) covered(left, top, right, bottom int) uint32 {
	left, right, top, bottom = max(0, min(left, s.across)), max(0, min(right, s.across)), max(0, min(top, s.down)), max(0, min(bottom, s.down))
	row := s.across + 1
	return s.sums[bottom*row+right] - s.sums[top*row+right] - s.sums[bottom*row+left] + s.sums[top*row+left]
}

func (s *stamp) paint(p *painter, at point, ratio float64, c color.Color, alpha float64) {
	left, top := p.origin.x+at.x*p.scale, p.origin.y+at.y*p.scale
	each := finer / ratio
	part := image.Rect(int(math.Floor(left)), int(math.Floor(top)), int(math.Ceil(left+float64(s.across)/each))+1, int(math.Ceil(top+float64(s.down)/each))+1).Intersect(p.to.Rect)
	if part.Empty() {
		return
	}
	edge := func(pixel int, from float64) int { return int(math.Round((float64(pixel) - from) * each)) }
	is := premultiplied(seeThrough(c, alpha*p.alpha))
	most := uint32(0xff * each * each)
	for y := part.Min.Y; y < part.Max.Y; y++ {
		on, above, below := p.to.Pix[p.to.PixOffset(0, y):], edge(y, top), edge(y+1, top)
		for x := part.Min.X; x < part.Max.X; x++ {
			if covered := s.covered(edge(x, left), above, edge(x+1, left), below); covered != 0 {
				is.over(on[4*x:4*x+4:4*x+4], min(0xffff, covered*0xffff/most))
			}
		}
	}
}
