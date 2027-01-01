package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	changesWide  = 340
	changesHigh  = 440
	changesAbove = 44
	changeName   = 108
	changePad    = 8
	didMark      = 26
	chipHeight   = 18
	chipGap      = 4
)

func unlaid(objects ...fyne.CanvasObject) *fyne.Container { return &fyne.Container{Objects: objects} }

func said(text string, size float32, bold bool, colour fyne.ThemeColorName) *canvas.Text {
	t := canvas.NewText(text, theme.Color(colour))
	t.TextSize, t.TextStyle.Bold = size, bold
	return t
}

func paragraph(text string, size, width float32, colour fyne.ThemeColorName) fyne.CanvasObject {
	lines := container.New(layout.NewCustomPaddedVBoxLayout(0))
	for _, line := range wrapped(text, size, width, fyne.TextStyle{}) {
		lines.Add(said(line, size, false, colour))
	}
	return lines
}

func endTruncated(text string, size, width float32) string {
	shown := text
	for runes := []rune(text); len(runes) > 0 && fyne.MeasureText(shown, size, fyne.TextStyle{}).Width > width; {
		runes = runes[:len(runes)-1]
		shown = string(runes) + "…"
	}
	return shown
}

type pressable struct {
	widget.BaseWidget
	back    *canvas.Rectangle
	content fyne.CanvasObject
	press   func()
}

func newPressable(content fyne.CanvasObject, radius float32, press func()) *pressable {
	p := &pressable{back: canvas.NewRectangle(color.Transparent), content: content, press: press}
	p.back.CornerRadius = radius
	p.ExtendBaseWidget(p)
	return p
}

func (p *pressable) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(p.back, p.content))
}

func (p *pressable) Tapped(*fyne.PointEvent) { p.press() }

func (p *pressable) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (p *pressable) MouseIn(*desktop.MouseEvent) { p.over(theme.Color(theme.ColorNameHover)) }

func (p *pressable) MouseMoved(*desktop.MouseEvent) {}

func (p *pressable) MouseOut() { p.over(color.Transparent) }

func (p *pressable) over(c color.Color) {
	p.back.FillColor = c
	p.back.Refresh()
}

type followedChanges struct {
	v            *followedView
	line, list   *fyne.Container
	scroll       *container.Scroll
	opened, more bool
}

func newFollowedChanges(v *followedView) *followedChanges {
	return &followedChanges{v: v, line: unlaid(), list: unlaid(), scroll: container.NewVScroll(unlaid())}
}

func (c *followedChanges) turn() bool {
	c.opened = !c.opened
	c.build()
	return true
}

func (c *followedChanges) build() {
	page := c.v.now.Page
	c.line.Hidden, c.list.Hidden = page.Listed || page.Changes.Height == 0, !page.Listed && !c.opened
	if !c.line.Hidden {
		c.buildLine(page.Changes)
	}
	if c.list.Hidden {
		c.list.Refresh()
		return
	}
	at, size, back := fyne.NewPos(float32(page.Changes.X), float32(page.Changes.Y)), fyne.NewSize(float32(page.Changes.Width), float32(page.Changes.Height)), canvas.NewRectangle(theme.Color(theme.ColorNameBackground))
	rows := c.rows(size.Width)
	title := said(c.v.now.Changes.Title, 11, true, theme.ColorNamePlaceHolder)
	title.Resize(title.MinSize())
	head := title.MinSize().Height + 16
	if !page.Listed {
		size.Width = min(changesWide, size.Width-16)
		rows = c.rows(size.Width)
		size.Height = min(changesHigh, float32(page.Drawing.Height)-8, head+rows.MinSize().Height+8)
		at = fyne.NewPos(at.X+8, at.Y+float32(page.Changes.Height)-changesAbove-size.Height)
		back.FillColor, back.CornerRadius = theme.Color(theme.ColorNameOverlayBackground), 10
		back.StrokeColor, back.StrokeWidth = tint(theme.ColorNameForeground, 40), 1
	}
	title.Move(fyne.NewPos(2*changePad, 11))
	back.Resize(size)
	c.scroll.Content = rows
	c.scroll.Move(fyne.NewPos(0, head))
	c.scroll.Resize(fyne.NewSize(size.Width, size.Height-head-6))
	c.scroll.Refresh()
	c.list.Objects = []fyne.CanvasObject{back, title, c.scroll}
	if page.Listed {
		rule := canvas.NewRectangle(theme.Color(theme.ColorNameSeparator))
		rule.Resize(fyne.NewSize(1, size.Height))
		rule.Move(fyne.NewPos(size.Width-1, 0))
		c.list.Objects = append(c.list.Objects, rule)
	}
	c.list.Move(at)
	c.list.Resize(size)
	c.list.Refresh()
}

func (c *followedChanges) rows(width float32) fyne.CanvasObject {
	is, inside := c.v.now.Changes, width-4*changePad
	rows := container.New(layout.NewCustomPaddedVBoxLayout(0))
	for _, change := range is.Each {
		shown := c.v.now.Shown != nil && c.v.now.Shown.Key == change.Key
		if !shown && change.Here != "reached" && (change.Here == "" || !c.more) {
			continue
		}
		row := newPressable(padded(4, 4, changePad, changePad, c.oneLine(change, shown, inside)), 7, func() {
			c.opened = false
			c.v.again(change, c.v.clock())
			c.v.places()
			c.v.animate()
		})
		if shown {
			rows.Add(c.shown(row, inside))
		} else {
			rows.Add(row)
		}
	}
	if is.None != "" && len(rows.Objects) == 0 {
		rows.Add(padded(6, 6, changePad, changePad, paragraph(is.None, 11, inside, theme.ColorNamePlaceHolder)))
	}
	if is.Others != "" {
		says := is.Others
		if c.more {
			says = is.Fewer
		}
		rows.Add(newPressable(padded(6, 6, changePad, changePad, paragraph(says, 11, inside, theme.ColorNamePlaceHolder)), 7, func() {
			c.more = !c.more
			c.build()
		}))
	}
	return padded(0, 4, changePad, changePad, rows)
}

func (c *followedChanges) oneLine(change contract.RunStatusFollowedChange, shown bool, width float32) fyne.CanvasObject {
	at := said(change.At, 11, false, theme.ColorNameDisabled)
	if shown {
		return container.NewHBox(said(endTruncated(change.Name, 13, width-60), 13, true, theme.ColorNameForeground), layout.NewSpacer(), at)
	}
	name := said(endTruncated(change.Name, 12, changeName), 12, false, theme.ColorNameForeground)
	left := width - name.MinSize().Width - at.MinSize().Width - 3*theme.Padding()
	return container.NewHBox(name, said(endTruncated(change.What, 11, left), 11, false, theme.ColorNamePlaceHolder), layout.NewSpacer(), at)
}

func (c *followedChanges) shown(row fyne.CanvasObject, width float32) fyne.CanvasObject {
	is, back := c.v.now.Shown, canvas.NewRectangle(tint(theme.ColorNamePrimary, 28))
	back.CornerRadius = 7
	lines := container.New(layout.NewCustomPaddedVBoxLayout(4))
	for did, text := range []string{is.Changed, is.New, is.Same} {
		if text != "" {
			lines.Add(container.NewBorder(nil, nil, markOf(did), nil, paragraph(text, 11.5, width-didMark-2*theme.Padding(), theme.ColorNameForeground)))
		}
	}
	lines.Add(padded(3, 3, 0, 0, c.chips(width, false)))
	lines.Add(paragraph(is.Took, 11, width, theme.ColorNamePlaceHolder))
	return container.NewStack(back, container.New(layout.NewCustomPaddedVBoxLayout(0), row, padded(0, 8, changePad, changePad, lines)))
}

func (c *followedChanges) chips(width float32, oneLine bool) *fyne.Container {
	is, all, at, wide := c.v.now.Shown, unlaid(), fyne.Position{}, float32(0)
	put := func(o fyne.CanvasObject, size fyne.Size) bool {
		if at.X > 0 && at.X+size.Width > width {
			if oneLine {
				return false
			}
			at = fyne.NewPos(0, at.Y+chipHeight+chipGap)
		}
		o.Resize(size)
		o.Move(at.AddXY(0, (chipHeight-size.Height)/2))
		all.Add(o)
		at.X += size.Width + chipGap
		wide = max(wide, at.X-chipGap)
		return true
	}
	says := said(is.Reached, 11.5, false, theme.ColorNamePlaceHolder)
	put(says, says.MinSize())
	for _, end := range is.Ends {
		if !put(c.chip(end)) {
			break
		}
	}
	all.Layout = sizedAs(fyne.NewSize(wide, at.Y+chipHeight))
	return all
}

type sizedAs fyne.Size

func (s sizedAs) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size(s) }

func (sizedAs) Layout([]fyne.CanvasObject, fyne.Size) {}

func (c *followedChanges) chip(end contract.RunStatusFollowedReached) (fyne.CanvasObject, fyne.Size) {
	back, colour := canvas.NewRectangle(theme.Color(theme.ColorNamePrimary)), theme.ColorNameForegroundOnPrimary
	if end.Here {
		back.FillColor, back.StrokeColor, back.StrokeWidth, colour = color.Transparent, c.v.colours["line"], 1, theme.ColorNameForeground
	}
	back.CornerRadius = chipHeight / 2
	title := said(end.Title, 11, false, colour)
	size := fyne.NewSize(title.MinSize().Width+14, chipHeight)
	content := container.NewStack(back, container.NewCenter(title))
	if end.Here {
		return content, size
	}
	return newPressable(content, chipHeight/2, func() {
		c.opened = false
		c.v.goes(end.Press)
	}), size
}

func markOf(did int) fyne.CanvasObject {
	blue := theme.Color(theme.ColorNamePrimary)
	room := canvas.NewRectangle(color.Transparent)
	room.SetMinSize(fyne.NewSize(didMark, 14))
	mark := unlaid()
	put := func(o fyne.CanvasObject, x, y, width, height float32) {
		o.Move(fyne.NewPos(x, y))
		o.Resize(fyne.NewSize(width, height))
		mark.Add(o)
	}
	if did == 0 {
		put(canvas.NewCircle(blue), 5.5, 4, 7, 7)
		return container.NewStack(room, mark)
	}
	pill := canvas.NewRectangle(blue)
	pill.CornerRadius = 4.5
	if did == 2 {
		pill.FillColor, pill.StrokeColor, pill.StrokeWidth = theme.Color(theme.ColorNameOverlayBackground), blue, 1.3
		put(canvas.NewRectangle(blue), 20.5, 5.4, 5, 1.3)
		put(canvas.NewRectangle(blue), 20.5, 8.6, 5, 1.3)
	}
	put(pill, 1, 3, 16, 9)
	return container.NewStack(room, mark)
}

func (c *followedChanges) buildLine(at contract.RunStatusFrame) {
	size, shown := fyne.NewSize(float32(at.Width), float32(at.Height)), c.v.now.Shown
	back, rule := canvas.NewRectangle(theme.Color(theme.ColorNameBackground)), canvas.NewRectangle(theme.Color(theme.ColorNameSeparator))
	back.Resize(size)
	rule.Resize(fyne.NewSize(size.Width, 1))
	c.line.Objects = []fyne.CanvasObject{back, rule}
	put := func(o fyne.CanvasObject, x float32) float32 {
		o.Resize(o.MinSize())
		o.Move(fyne.NewPos(x, (size.Height-o.MinSize().Height)/2))
		c.line.Add(o)
		return x + o.MinSize().Width
	}
	latest := newPressable(padded(5, 5, changePad, changePad, said(c.v.now.Changes.Latest+" ⌃", 12, false, theme.ColorNamePlaceHolder)), 6, func() { c.turn() })
	end := size.Width - zoomBeside - latest.MinSize().Width
	put(latest, end)
	if shown == nil {
		put(padded(5, 5, changePad, changePad, said(c.v.now.Changes.None, 12, false, theme.ColorNamePlaceHolder)), changePad)
	} else {
		icons := c.v.now.Page.As == "icons"
		parts := container.New(layout.NewCustomPaddedHBoxLayout(7), said(shown.Name, 13, true, theme.ColorNameForeground))
		if !icons {
			time := said(shown.At, 11, false, theme.ColorNameDisabled)
			left := end - changePad - 2*changePad - parts.MinSize().Width - time.MinSize().Width - 14 - 6 - c.chips(size.Width, true).MinSize().Width
			parts.Add(said(endTruncated(shown.What, 12, max(40, left)), 12, false, theme.ColorNamePlaceHolder))
			parts.Add(time)
		}
		one := newPressable(padded(4, 4, changePad, changePad, parts), 6, func() {
			c.v.play(c.v.now.shown, true, c.v.clock())
			c.v.places()
			c.v.animate()
		})
		from := put(one, changePad) + 6
		put(c.chips(end-from, true), from)
	}
	c.line.Move(fyne.NewPos(float32(at.X), float32(at.Y)))
	c.line.Resize(size)
	c.line.Refresh()
}
