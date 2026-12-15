package ui

import (
	"reflect"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Notifications struct {
	cli     cli.CLI
	async   Async
	now     func() time.Time
	show    func(contract.ClickOutput)
	openURL func(string) error

	filter        string
	shown         int
	list          []contract.ListedNotification
	loaded        bool
	loadError     string
	errTitle, err string
	waiting       int
	acknowledging map[string]bool
	words         *contract.Section

	scroll *container.Scroll
}

const notificationsPage = 50

func NewNotifications(c cli.CLI, async Async, show func(contract.ClickOutput)) *Notifications {
	n := &Notifications{cli: c, async: async, now: time.Now, show: show, openURL: openURL,
		shown: notificationsPage, acknowledging: map[string]bool{}}
	n.scroll = container.NewVScroll(container.NewVBox())
	n.refresh()
	return n
}

func (n *Notifications) Content() fyne.CanvasObject { return n.scroll }

func (n *Notifications) Load() {
	filter, limit, worded := n.filter, n.shown+1, n.words != nil
	n.async(func() func() {
		var paths contract.PathsOutput
		if !worded {
			paths, _ = n.cli.Paths()
		}
		list, err := n.cli.NotificationsList(listFlags(filter, limit))
		return func() {
			changed := false
			for _, w := range paths.Sections {
				if w.Name == "notifications" && n.words == nil {
					n.words, changed = &w, true
				}
			}
			if filter != n.filter || limit != n.shown+1 {
				if changed {
					n.refresh()
				}
				return
			}
			changed = changed || !n.loaded
			switch {
			case err != nil:
				changed = changed || n.loadError != err.Error()
				n.loadError = err.Error()
			default:
				changed = changed || n.loadError != "" || !reflect.DeepEqual(list, n.list)
				n.list, n.loadError = list, ""
			}
			n.loaded = true
			if changed {
				n.refresh()
			}
		}
	})
}

func (n *Notifications) Update(s *contract.RunStatus) {
	waiting := 0
	if s != nil {
		waiting = s.PendingAcknowledgements
	}
	if waiting != n.waiting {
		n.waiting = waiting
		n.refresh()
	}
	n.Load()
}

func (n *Notifications) wording() contract.Section {
	if n.words == nil {
		return contract.Section{}
	}
	return *n.words
}

func (n *Notifications) choose(filter string) {
	if n.filter == filter {
		filter = ""
	}
	n.filter, n.shown, n.loaded, n.list = filter, notificationsPage, false, nil
	n.refresh()
	n.Load()
}

func (n *Notifications) more() {
	n.shown += notificationsPage
	n.Load()
}

func (n *Notifications) acknowledge(key string, ids func() ([]string, error)) {
	n.acknowledging[key], n.err = true, ""
	n.refresh()
	n.async(func() func() {
		list, err := ids()
		if err == nil && len(list) > 0 {
			_, err = n.cli.NotificationsAck(list, cli.NotificationsAckFlags{})
		}
		return func() {
			delete(n.acknowledging, key)
			n.err = ""
			if err != nil {
				n.errTitle, n.err = "Couldn't acknowledge", err.Error()
			}
			n.refresh()
			n.Load()
		}
	})
}

func (n *Notifications) waitingIDs() ([]string, error) {
	list, err := n.cli.NotificationsList(listFlags("waiting", 0))
	var ids []string
	for _, note := range list {
		ids = append(ids, note.ID)
	}
	return ids, err
}

func (n *Notifications) open(id string) {
	n.async(func() func() {
		click, err := n.cli.NotificationsOpen(id)
		if err == nil && click.Action == "open-url" && click.URL != "" {
			err = n.openURL(click.URL)
		}
		return func() {
			switch {
			case err != nil:
				n.errTitle, n.err = "Couldn't open it", err.Error()
				n.refresh()
			case click.Action != "open-url":
				n.show(click)
			}
		}
	})
}

func (n *Notifications) refresh() {
	content := padded(16, 16, 16, 16, n.render())
	setContent(n.scroll, content)
	content.Refresh()
	n.scroll.Refresh()
}

func (n *Notifications) render() fyne.CanvasObject {
	words := n.wording()
	subtitle := words.Subtitle
	switch w := n.waiting; {
	case w == 1:
		subtitle = "1 needs acknowledgement. The dot stays yellow until you acknowledge it."
	case w > 1:
		subtitle = itoa(w) + " need acknowledgement. The dot stays yellow until you acknowledge them."
	}
	title := lines(pageTitle("Notifications"), secondary(subtitle))
	var all fyne.CanvasObject = container.NewHBox()
	if n.waiting > 1 {
		b := widget.NewButton("Acknowledge All", func() { n.acknowledge("*", n.waitingIDs) })
		if n.acknowledging["*"] {
			b.Disable()
		}
		all = container.NewCenter(b)
	}
	box := container.NewVBox(container.NewBorder(nil, nil, nil, all, title), n.pills())
	if n.err != "" {
		box.Add(banner(n.errTitle, n.err))
	}
	switch {
	case n.loadError != "":
		box.Add(banner("Couldn't read notifications", n.loadError))
	case n.loaded && len(n.list) == 0:
		box.Add(n.empty())
	case n.loaded:
		shown := n.list[:min(n.shown, len(n.list))]
		var rows []fyne.CanvasObject
		for i, note := range shown {
			if i > 0 {
				rows = append(rows, notificationDivider())
			}
			rows = append(rows, n.row(note))
		}
		box.Add(card(false, rows...))
		if len(n.list) > len(shown) {
			b := widget.NewButtonWithIcon("Show More", theme.MenuExpandIcon(), n.more)
			b.Importance = widget.LowImportance
			box.Add(container.NewCenter(b))
		}
	default:
		box.Add(spinner())
	}
	return box
}

func (n *Notifications) pills() fyne.CanvasObject {
	row := container.NewHBox()
	for _, f := range n.wording().Filters {
		filter := f.Filter
		row.Add(newPill(f.Title, n.filter == filter, func() { n.choose(filter) }))
	}
	return padded(4, 4, 0, 0, row)
}

func (n *Notifications) empty() fyne.CanvasObject {
	words := n.wording()
	title, hint := words.EmptyTitle, words.Empty
	for _, f := range words.Filters {
		if f.Filter == n.filter {
			title, hint = f.EmptyTitle, f.Empty
		}
	}
	check := widget.NewIcon(theme.NewSuccessThemedResource(theme.ConfirmIcon()))
	heading := widget.NewLabelWithStyle(title, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	sub := secondary(hint)
	sub.Segments[0].(*widget.TextSegment).Style.Alignment = fyne.TextAlignCenter
	return card(false, padded(28, 28, 16, 16, container.NewVBox(container.NewCenter(sized(36, check)), heading, sub)))
}

func notificationIcon(note contract.ListedNotification) fyne.Resource {
	if icon := hookIcon(note.Icon); icon != nil {
		return icon
	}
	return theme.SettingsIcon()
}

func (n *Notifications) row(note contract.ListedNotification) fyne.CanvasObject {
	icon := widget.NewIcon(theme.NewPrimaryThemedResource(notificationIcon(note)))
	if !note.Waiting {
		icon = widget.NewIcon(notificationIcon(note))
	}
	title := widget.NewLabelWithStyle(note.Title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.Truncation = fyne.TextTruncateEllipsis
	var at fyne.CanvasObject = secondaryLine(when(note.At, n.now()))
	if note.Remote != "" {
		at = container.NewHBox(tag(note.Remote, ""), at)
	}
	body := lines(container.NewBorder(nil, nil, nil, at, title))
	textLines := 2
	if note.Waiting {
		textLines = waitingLines
	}
	if text := strings.Join(strings.Fields(note.Body), " "); text != "" {
		body.Add(clipped(text, textLines))
	}
	id := note.ID
	switch {
	case !note.Waiting:
	case n.acknowledging[id]:
		body.Add(container.NewHBox(spinner()))
	default:
		ack := widget.NewButton("Acknowledge", func() { n.acknowledge(id, func() ([]string, error) { return []string{id}, nil }) })
		ack.Importance = widget.HighImportance
		body.Add(padded(2, 2, 0, 0, container.NewHBox(ack)))
	}
	lead := container.NewVBox(padded(theme.InnerPadding(), 0, 0, 6, sized(20, icon)))
	r := newLinkRow(func() { n.open(id) }, padded(4, 4, 0, 0, container.NewBorder(nil, nil, lead, nil, body)))
	r.copies = []copyItem{{"Copy Title", note.Title}, {"Copy Text", note.Body}}
	return r
}

func notificationDivider() fyne.CanvasObject {
	return padded(0, 0, rowInset+20+6, 0, widget.NewSeparator())
}

const waitingLines = 4

func clipped(s string, lines int) fyne.CanvasObject {
	t := secondary(s)
	t.Truncation = fyne.TextTruncateEllipsis
	return container.New(&linesTallLayout{lines: lines, text: s}, t)
}

const narrowestBody = 480

func wrappedLines(text string, width float32, style fyne.TextStyle) int {
	n, line := 1, ""
	for _, word := range strings.Fields(text) {
		next := word
		if line != "" {
			next = line + " " + word
		}
		if line != "" && fyne.MeasureText(next, theme.TextSize(), style).Width > width {
			n, next = n+1, word
		}
		line = next
	}
	return n
}

type linesTallLayout struct {
	lines int
	text  string
	width float32
}

func (l *linesTallLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	l.width = size.Width
	for _, o := range objects {
		o.Move(fyne.Position{})
		o.Resize(size)
	}
}

func (l *linesTallLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	style := fyne.TextStyle{}
	line := fyne.MeasureText("M", theme.TextSize(), style).Height
	width := l.width - 2*theme.InnerPadding()
	if width <= 0 {
		width = narrowestBody
	}
	n := min(wrappedLines(l.text, width, style), l.lines)
	return fyne.NewSize(0, float32(n)*line+float32(n-1)*theme.LineSpacing()+2*theme.InnerPadding())
}

type pill struct {
	widget.BaseWidget
	label  string
	chosen bool
	tap    func()
	bg     *canvas.Rectangle
}

func newPill(label string, chosen bool, tap func()) *pill {
	p := &pill{label: label, chosen: chosen, tap: tap, bg: canvas.NewRectangle(tint(theme.ColorNameForeground, 15))}
	p.ExtendBaseWidget(p)
	return p
}

func (p *pill) CreateRenderer() fyne.WidgetRenderer {
	t := canvas.NewText(p.label, theme.Color(theme.ColorNameForeground))
	t.TextStyle = fyne.TextStyle{Bold: p.chosen}
	p.bg.CornerRadius = theme.TextSize()
	p.bg.StrokeWidth = 1
	p.bg.StrokeColor = tint(theme.ColorNameForeground, 30)
	if p.chosen {
		p.bg.FillColor = theme.Color(theme.ColorNamePrimary)
		p.bg.StrokeColor = theme.Color(theme.ColorNamePrimary)
		t.Color = theme.Color(theme.ColorNameForegroundOnPrimary)
	}
	return widget.NewSimpleRenderer(container.NewStack(p.bg, padded(5, 5, 12, 12, t)))
}

func (p *pill) Tapped(*fyne.PointEvent) { p.tap() }

func (p *pill) MouseIn(*desktop.MouseEvent) {
	if !p.chosen {
		p.bg.FillColor = tint(theme.ColorNameForeground, 30)
		p.bg.Refresh()
	}
}

func (p *pill) MouseMoved(*desktop.MouseEvent) {}

func (p *pill) MouseOut() {
	if !p.chosen {
		p.bg.FillColor = tint(theme.ColorNameForeground, 15)
		p.bg.Refresh()
	}
}

func (p *pill) Cursor() desktop.Cursor { return desktop.PointerCursor }

func listFlags(filter string, limit int) cli.NotificationsListFlags {
	f := cli.NotificationsListFlags{}
	switch filter {
	case "":
	case "waiting":
		f.Waiting = true
	default:
		f.Source = filter
	}
	if limit > 0 {
		f.Limit = &limit
	}
	return f
}
