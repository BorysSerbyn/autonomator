package ui

import (
	"image/color"
	"net/url"
	"regexp"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const rowInset = 14

func padded(top, bottom, left, right float32, o fyne.CanvasObject) fyne.CanvasObject {
	return container.New(layout.NewCustomPaddedLayout(top, bottom, left, right), o)
}

func setContent(s *container.Scroll, o fyne.CanvasObject) {
	offset := s.Offset
	s.Content = o
	s.Refresh()
	s.ScrollToOffset(offset)
	if app := fyne.CurrentApp(); app != nil {
		if c := app.Driver().CanvasForObject(s); c != nil {
			c.Refresh(s)
		}
	}
}

func tint(c fyne.ThemeColorName, a uint8) color.Color {
	r, g, b, _ := theme.Color(c).RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: a}
}

func card(nested bool, objects ...fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(tint(theme.ColorNameForeground, 11))
	bg.StrokeColor = tint(theme.ColorNameForeground, 24)
	bg.StrokeWidth = 1
	bg.CornerRadius = 10
	if nested {
		bg.FillColor = tint(theme.ColorNameForeground, 9)
		bg.StrokeColor = tint(theme.ColorNameForeground, 18)
		bg.CornerRadius = 8
	}
	return container.NewStack(bg, container.New(&stackLayout{}, objects...))
}

type stackLayout struct{}

func (*stackLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	y := float32(0)
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h
	}
}

func (*stackLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		s.Width = max(s.Width, m.Width)
		s.Height += m.Height
	}
	return s
}

func lines(objects ...fyne.CanvasObject) *fyne.Container {
	return container.New(&linesLayout{gap: 2}, objects...)
}

type linesLayout struct{ gap float32 }

func (l *linesLayout) spacing() float32 { return l.gap - 2*theme.InnerPadding() }

func (l *linesLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	y := float32(0)
	for _, o := range objects {
		if !shown(o) {
			continue
		}
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h + l.spacing()
	}
}

func shown(o fyne.CanvasObject) bool { return o.Visible() && o.MinSize().Height > 0 }

func (l *linesLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	n := 0
	for _, o := range objects {
		if !shown(o) {
			continue
		}
		m := o.MinSize()
		s.Width = max(s.Width, m.Width)
		s.Height += m.Height
		n++
	}
	if n > 1 {
		s.Height += float32(n-1) * l.spacing()
	}
	return s
}

func divider() fyne.CanvasObject {
	return padded(0, 0, rowInset, 0, widget.NewSeparator())
}

func text(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.Wrapping = fyne.TextWrapWord
	return l
}

func selectable(s string) *widget.Label {
	l := text(s)
	l.Selectable = true
	return l
}

func pageTitle(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.TextStyle = fyne.TextStyle{Bold: true}
	l.SizeName = theme.SizeNameHeadingText
	l.Wrapping = fyne.TextWrapWord
	return l
}

func heading(s string, prominent bool) *widget.Label {
	l := widget.NewLabel(s)
	l.TextStyle = fyne.TextStyle{Bold: true}
	if prominent {
		l.SizeName = theme.SizeNameSubHeadingText
	}
	l.Wrapping = fyne.TextWrapWord
	return l
}

func secondary(s string) *widget.RichText {
	t := widget.NewRichText(&widget.TextSegment{Text: s, Style: widget.RichTextStyle{
		ColorName: theme.ColorNamePlaceHolder, SizeName: theme.SizeNameText, Inline: true,
	}})
	t.Wrapping = fyne.TextWrapWord
	return t
}

func headerSummary(s string, danger bool) *widget.Label {
	l := text(s)
	l.Selectable = true
	l.Importance = widget.LowImportance
	if danger {
		l.Importance = widget.DangerImportance
	}
	return l
}

func summaryText(s string, danger bool) *widget.RichText {
	colour := theme.ColorNamePlaceHolder
	if danger {
		colour = theme.ColorNameError
	}
	t := widget.NewRichText(&widget.TextSegment{Text: s, Style: widget.RichTextStyle{
		ColorName: colour, SizeName: theme.SizeNameText, Inline: true, Alignment: fyne.TextAlignTrailing,
	}})
	t.Truncation = fyne.TextTruncateEllipsis
	return t
}

func leadingIcon(icon fyne.CanvasObject) fyne.CanvasObject {
	top := theme.InnerPadding() + (theme.TextSize()*1.3-theme.IconInlineSize())/2
	return container.NewVBox(padded(top, 0, 0, 0, icon))
}

func secondaryLine(s string) *widget.RichText {
	t := secondary(s)
	t.Wrapping = fyne.TextWrapOff
	return t
}

func errorRow(message string) fyne.CanvasObject {
	l := selectable(message)
	l.Importance = widget.DangerImportance
	icon := widget.NewIcon(theme.NewErrorThemedResource(theme.ErrorIcon()))
	return withCopy(container.NewBorder(nil, nil, leadingIcon(icon), nil, l), message)
}

func problemsRow(ps []contract.RunStatusReason) []fyne.CanvasObject {
	if len(ps) == 0 {
		return nil
	}
	return []fyne.CanvasObject{infoRow("Problems", problemLines(ps)...)}
}

func problemLines(ps []contract.RunStatusReason) []fyne.CanvasObject {
	var shown []fyne.CanvasObject
	for _, p := range ps {
		shown = append(shown, withCopy(container.NewBorder(nil, nil, healthDot(p.Health, false, 8), nil, selectable(p.Text)), p.Text))
		if p.Fix != "" {
			shown = append(shown, secondary(p.Fix))
		}
	}
	return shown
}

func banner(title, message string) fyne.CanvasObject {
	icon := widget.NewIcon(theme.NewErrorThemedResource(theme.ErrorIcon()))
	bg := canvas.NewRectangle(tint(theme.ColorNameError, 26))
	bg.StrokeColor = tint(theme.ColorNameError, 77)
	bg.StrokeWidth = 1
	bg.CornerRadius = 10
	body := lines(heading(title, false))
	if message != "" {
		body.Add(withCopy(selectableQuiet(message), message))
	}
	return container.NewStack(bg, padded(4, 4, 12, 6, container.NewBorder(nil, nil, leadingIcon(icon), nil, body)))
}

const tagWidth = 260

func tag(s string, colour fyne.ThemeColorName) fyne.CanvasObject {
	if colour == "" {
		colour = theme.ColorNameForeground
	}
	bg := canvas.NewRectangle(tint(colour, 31))
	bg.CornerRadius = theme.CaptionTextSize()
	t := canvas.NewText(middleTruncated(s, theme.CaptionTextSize(), tagWidth), theme.Color(colour))
	if colour == theme.ColorNameForeground {
		t.Color = theme.Color(theme.ColorNamePlaceHolder)
	}
	t.TextSize = theme.CaptionTextSize()
	t.TextStyle = fyne.TextStyle{Bold: true}
	return container.NewCenter(container.NewStack(bg, padded(2, 2, 7, 7, t)))
}

func spinner() fyne.CanvasObject {
	a := widget.NewActivity()
	a.Start()
	return container.NewCenter(a)
}

func Reading() fyne.CanvasObject { return spinner() }

func fixedWidth(w float32, o fyne.CanvasObject) fyne.CanvasObject {
	return container.New(&widthLayout{width: w}, o)
}

type widthLayout struct{ width float32 }

func (l *widthLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objects {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(fyne.NewSize(l.width, size.Height))
	}
}

func (l *widthLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	h := float32(0)
	for _, o := range objects {
		h = max(h, o.MinSize().Height)
	}
	return fyne.NewSize(l.width, h)
}

func trailing(o fyne.CanvasObject, widest float32) fyne.CanvasObject {
	return container.New(&trailingLayout{widest: widest}, o)
}

type trailingLayout struct{ widest float32 }

func (l *trailingLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	width := min(l.widest, size.Width)
	for _, o := range objects {
		o.Move(fyne.NewPos(size.Width-width, 0))
		o.Resize(fyne.NewSize(width, size.Height))
	}
}

func (l *trailingLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return (&stackLayout{}).MinSize(objects)
}

func right(o ...fyne.CanvasObject) fyne.CanvasObject {
	return container.NewHBox(append([]fyne.CanvasObject{layout.NewSpacer()}, o...)...)
}

type disclosure struct {
	widget.BaseWidget
	open     bool
	content  fyne.CanvasObject
	toggle   func()
	hover    *canvas.Rectangle
	vertical float32
	copies   []copyItem
	first    fyne.CanvasObject
}

func newDisclosure(open, prominent bool, toggle func(), content fyne.CanvasObject) *disclosure {
	d := &disclosure{open: open, content: content, toggle: toggle, hover: canvas.NewRectangle(color.Transparent), vertical: 8}
	if prominent {
		d.vertical = 11
	}
	d.ExtendBaseWidget(d)
	return d
}

func (d *disclosure) CreateRenderer() fyne.WidgetRenderer {
	mark := container.NewCenter(padded(0, 0, 0, 4, chevron(d.open)))
	row := fyne.CanvasObject(container.NewBorder(nil, nil, mark, nil, d.content))
	if d.first != nil {
		row = besideFirst(mark, d.first, d.content)
	}
	return widget.NewSimpleRenderer(container.NewStack(d.hover, padded(d.vertical-6, d.vertical-6, rowInset-2, rowInset, row)))
}

func (d *disclosure) Tapped(*fyne.PointEvent) { d.toggle() }

func (d *disclosure) TappedSecondary(ev *fyne.PointEvent) { showCopyMenu(d, ev, d.copies) }

func (d *disclosure) MouseIn(*desktop.MouseEvent) {
	d.hover.FillColor = theme.Color(theme.ColorNameHover)
	d.hover.Refresh()
}

func (d *disclosure) MouseMoved(*desktop.MouseEvent) {}

func (d *disclosure) MouseOut() {
	d.hover.FillColor = color.Transparent
	d.hover.Refresh()
}

func (d *disclosure) Cursor() desktop.Cursor { return desktop.PointerCursor }

type flow struct {
	gap   float32
	width float32
}

func newFlow(objects ...fyne.CanvasObject) *fyne.Container {
	return container.New(&flow{gap: 6, width: 420}, objects...)
}

func (f *flow) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	f.width = size.Width
	f.place(objects, size.Width, true)
}

func (f *flow) MinSize(objects []fyne.CanvasObject) fyne.Size {
	widest := float32(0)
	for _, o := range objects {
		widest = max(widest, o.MinSize().Width)
	}
	return fyne.NewSize(widest, f.place(objects, max(f.width, widest), false))
}

func (f *flow) place(objects []fyne.CanvasObject, width float32, move bool) float32 {
	x, y, line := float32(0), float32(0), float32(0)
	for _, o := range objects {
		m := o.MinSize()
		if x > 0 && x+m.Width > width {
			x, y, line = 0, y+line+f.gap, 0
		}
		if move {
			o.Move(fyne.NewPos(x, y))
			o.Resize(m)
		}
		x += m.Width + f.gap
		line = max(line, m.Height)
	}
	return y + line
}

func chips(names []string, marked map[string]bool) fyne.CanvasObject {
	if len(names) == 0 {
		return secondary("None")
	}
	objects := make([]fyne.CanvasObject, 0, len(names))
	for _, n := range names {
		c := fyne.ThemeColorName("")
		if marked[n] {
			c = theme.ColorNameWarning
		}
		objects = append(objects, tag(n, c))
	}
	return padded(theme.InnerPadding()-2, 0, theme.InnerPadding(), 0, newFlow(objects...))
}

func infoRow(label string, content ...fyne.CanvasObject) fyne.CanvasObject {
	l := secondary(label)
	return padded(0, 0, rowInset-8, rowInset, container.NewBorder(nil, nil,
		container.NewVBox(fixedWidth(110, l)), nil, container.NewVBox(content...)))
}

var (
	codeSpan = regexp.MustCompile("`[^`]+`")
	webLink  = regexp.MustCompile(`https?://[^\s<>()"']+[^\s<>()"'.,;:!?]`)
)

func rich(line string) *widget.RichText {
	var segments []widget.RichTextSegment
	plain := func(s string) {
		for s != "" {
			loc := webLink.FindStringIndex(s)
			if loc == nil {
				segments = append(segments, &widget.TextSegment{Text: s, Style: widget.RichTextStyleInline})
				return
			}
			if loc[0] > 0 {
				segments = append(segments, &widget.TextSegment{Text: s[:loc[0]], Style: widget.RichTextStyleInline})
			}
			if u, err := url.Parse(s[loc[0]:loc[1]]); err == nil {
				segments = append(segments, &widget.HyperlinkSegment{Text: s[loc[0]:loc[1]], URL: u})
			}
			s = s[loc[1]:]
		}
	}
	for line != "" {
		loc := codeSpan.FindStringIndex(line)
		if loc == nil {
			plain(line)
			break
		}
		plain(line[:loc[0]])
		segments = append(segments, &widget.TextSegment{Text: strings.Trim(line[loc[0]:loc[1]], "`"), Style: widget.RichTextStyleCodeInline})
		line = line[loc[1]:]
	}
	t := widget.NewRichText(segments...)
	t.Wrapping = fyne.TextWrapWord
	return t
}

type commitEntry struct {
	widget.Entry
	committed string
	commit    func(string)
}

func newCommitEntry(win fyne.Window, value string, choices []string, commit func(string)) *commitEntry {
	e := &commitEntry{committed: value, commit: commit}
	if len(choices) > 0 {
		e.ActionItem = e.offers(win, choices)
	}
	e.ExtendBaseWidget(e)
	e.SetText(value)
	e.OnSubmitted = func(string) { e.save() }
	return e
}

func (e *commitEntry) save() {
	if e.Text == e.committed {
		return
	}
	e.committed = e.Text
	e.commit(e.Text)
}

func (e *commitEntry) offers(win fyne.Window, choices []string) fyne.CanvasObject {
	open := widget.NewButtonWithIcon("", theme.MenuDropDownIcon(), func() {
		var items []*fyne.MenuItem
		for _, c := range choices {
			items = append(items, fyne.NewMenuItem(c, func() {
				e.SetText(c)
				e.save()
			}))
		}
		widget.ShowPopUpMenuAtRelativePosition(fyne.NewMenu("", items...), win.Canvas(), fyne.NewPos(0, e.Size().Height), e)
	})
	open.Importance = widget.LowImportance
	return open
}

func typing(win fyne.Window) bool {
	e, on := win.Canvas().Focused().(*commitEntry)
	return on && e.Text != e.committed
}

func (e *commitEntry) FocusLost() {
	e.Entry.FocusLost()
	e.save()
}

const (
	successColour = theme.ColorNameSuccess
	captionSize   = theme.SizeNameCaptionText
)

func primaryIcon(name string) fyne.Resource { return theme.NewPrimaryThemedResource(icon(name)) }
func successIcon(name string) fyne.Resource { return theme.NewSuccessThemedResource(icon(name)) }
func refreshIcon() fyne.Resource            { return theme.ViewRefreshIcon() }

func icon(name string) fyne.Resource {
	switch name {
	case "check":
		return theme.ConfirmIcon()
	case "list":
		return ChecklistIcon
	}
	return theme.QuestionIcon()
}

func sized(side float32, o fyne.CanvasObject) fyne.CanvasObject {
	return container.NewGridWrap(fyne.NewSquareSize(side), o)
}

func picker(options []string, selected string, changed func(string)) (*widget.Select, fyne.CanvasObject) {
	sel := widget.NewSelect(options, nil)
	sel.Selected = selected
	sel.OnChanged = changed
	widest := float32(0)
	for _, o := range options {
		widest = max(widest, fyne.MeasureText(o, theme.TextSize(), fyne.TextStyle{}).Width)
	}
	return sel, fixedWidth(widest+theme.IconInlineSize()+4*theme.InnerPadding(), sel)
}

func confirmDialog(win fyne.Window) func(title, message, action string, yes func()) {
	return func(title, message, action string, yes func()) {
		d := dialog.NewConfirm(title, message, func(ok bool) {
			if ok {
				yes()
			}
		}, win)
		d.SetConfirmText(action)
		d.SetConfirmImportance(widget.DangerImportance)
		d.Show()
	}
}
