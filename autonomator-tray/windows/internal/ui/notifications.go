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
)

// Notifications is the Notifications screen: every one of the app's
// notifications (`notifications list`), those waiting for me to
// acknowledge them first, then the rest, each newest first, as the core
// orders them. Pills at the top filter them, one at a time: Needs
// acknowledgement (`--waiting`), System (`--source system`: the app's own)
// and Routines & hooks (`--source run`); tapping the one chosen again
// shows them all. Each is a row: an icon for its source, its title, when,
// its text cut to two lines; one waiting is taller, its text cut to four
// lines and Acknowledge under it (Acknowledge All in the header while more
// than one waits). A click on a row does what
// a click on the notification does (`notifications open <id>`); a
// right-click copies its title or text. A page at a time, Show More for
// the next. Read again when run status changes, redrawn only when what it
// lists changed.
// It mirrors autonomator-ui's Notifications and NotificationsView.
type Notifications struct {
	cli   cli.CLI
	async Async
	now   func() time.Time
	// show shows what a click on one says to (show-run, show-watcher, show-updates,
	// show-setup, show-app) in the app's window; openURL opens an open-url's
	// link.
	show    func(cli.ClickOutput)
	openURL func(string) error

	// filter is the pill chosen ("": none): waiting, system or run.
	filter string
	// shown is how many rows show; list what was read (one more than
	// shown when there are more).
	shown     int
	list      []cli.Notification
	loaded    bool
	loadError string
	// errTitle and err are why the last Acknowledge or click failed.
	errTitle, err string
	// waiting is how many wait to be acknowledged, from run status.
	waiting       []string
	acknowledging map[string]bool

	scroll *container.Scroll
}

// notificationsPage is how many rows show at first, and how many more each
// Show More adds.
const notificationsPage = 50

// The pills: their names and filters, in order.
var notificationFilters = []struct{ name, filter string }{
	{"Needs acknowledgement", "waiting"}, {"System", "system"}, {"Routines & hooks", "run"},
}

// NewNotifications makes the screen; show shows what a click on a row
// says to in the app's window. Load reads it, Update gives it run status.
func NewNotifications(c cli.CLI, async Async, show func(cli.ClickOutput)) *Notifications {
	n := &Notifications{cli: c, async: async, now: time.Now, show: show, openURL: openURL,
		shown: notificationsPage, acknowledging: map[string]bool{}}
	n.scroll = container.NewVScroll(container.NewVBox())
	n.refresh()
	return n
}

// Content is what the screen shows.
func (n *Notifications) Content() fyne.CanvasObject { return n.scroll }

// Load reads the page shown, and one more to know whether there are more.
func (n *Notifications) Load() {
	filter, limit := n.filter, n.shown+1
	n.async(func() func() {
		list, err := n.cli.Notifications(filter, limit)
		return func() {
			if filter != n.filter || limit != n.shown+1 {
				return // a filter or page chosen since: its own read shows it
			}
			changed := !n.loaded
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

// Update reads the list again (a run's end or an update may have added
// one) and counts what waits.
func (n *Notifications) Update(s *cli.RunStatus) {
	ids := []string{}
	if s != nil {
		for _, w := range s.Waiting {
			ids = append(ids, w.ID)
		}
	}
	if !reflect.DeepEqual(ids, n.waiting) {
		n.waiting = ids
		n.refresh()
	}
	n.Load()
}

// choose is a pill tapped: its filter, or none when it's the one chosen.
func (n *Notifications) choose(filter string) {
	if n.filter == filter {
		filter = ""
	}
	n.filter, n.shown, n.loaded, n.list = filter, notificationsPage, false, nil
	n.refresh()
	n.Load()
}

// more shows the next page.
func (n *Notifications) more() {
	n.shown += notificationsPage
	n.Load()
}

// acknowledge acknowledges one ("": every one waiting).
func (n *Notifications) acknowledge(id string) {
	key := id
	if key == "" {
		key = "*"
	}
	n.acknowledging[key], n.err = true, ""
	n.refresh()
	n.async(func() func() {
		var err error
		if id == "" {
			err = n.cli.Acknowledge()
		} else {
			err = n.cli.Acknowledge(id)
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

// open does what a click on the notification does: opens its link, or
// shows what it's about in the app's window.
func (n *Notifications) open(id string) {
	n.async(func() func() {
		click, err := n.cli.OpenNotification(id)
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
	subtitle := "Everything the app, your routines and your hooks told you, newest first."
	switch w := len(n.waiting); {
	case w == 1:
		subtitle = "1 needs acknowledgement. The dot stays yellow until you acknowledge it."
	case w > 1:
		subtitle = itoa(w) + " need acknowledgement. The dot stays yellow until you acknowledge them."
	}
	title := lines(pageTitle("Notifications"), secondary(subtitle))
	var all fyne.CanvasObject = container.NewHBox()
	if len(n.waiting) > 1 {
		b := widget.NewButton("Acknowledge All", func() { n.acknowledge("") })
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

// pills are the filters, the one chosen filled.
func (n *Notifications) pills() fyne.CanvasObject {
	row := container.NewHBox()
	for _, f := range notificationFilters {
		filter := f.filter
		row.Add(newPill(f.name, n.filter == filter, func() { n.choose(filter) }))
	}
	return padded(4, 4, 0, 0, row)
}

// empty says there's nothing to list, for the filter chosen.
func (n *Notifications) empty() fyne.CanvasObject {
	title, hint := "No notifications", "What the app, your routines and your hooks tell you shows here."
	switch n.filter {
	case "waiting":
		title, hint = "All caught up", "Nothing needs acknowledgement."
	case "system":
		title, hint = "No system notifications", "What the app itself tells you (a run that failed, an update) shows here."
	case "run":
		title, hint = "No notifications from routines or hooks", "What a routine or hook tells you in its run shows here."
	}
	check := widget.NewIcon(theme.NewSuccessThemedResource(theme.ConfirmIcon()))
	heading := widget.NewLabelWithStyle(title, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	sub := secondary(hint)
	sub.Segments[0].(*widget.TextSegment).Style.Alignment = fyne.TextAlignCenter
	return card(false, padded(28, 28, 16, 16, container.NewVBox(container.NewCenter(sized(36, check)), heading, sub)))
}

// notificationIcon is a notification's source: the app (gear) for the
// system's, a routine's clock or a hook's bolt for a run's.
func notificationIcon(note cli.Notification) fyne.Resource {
	switch {
	case note.Source != "run":
		return theme.SettingsIcon()
	case note.Hook:
		return BoltIcon
	}
	return ClockIcon
}

// row is one notification: its source's icon, its title and when, and its
// text cut to two lines; the whole row opens it, a right-click copies its
// title or text. One waiting is taller: its icon in the accent colour, its
// text cut to four lines, and Acknowledge on a line of its own under it,
// where the text starts, so nothing beside the text squeezes it.
func (n *Notifications) row(note cli.Notification) fyne.CanvasObject {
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
		ack := widget.NewButton("Acknowledge", func() { n.acknowledge(id) })
		ack.Importance = widget.HighImportance
		body.Add(padded(2, 2, 0, 0, container.NewHBox(ack)))
	}
	lead := container.NewVBox(padded(theme.InnerPadding(), 0, 0, 6, sized(20, icon)))
	r := newLinkRow(func() { n.open(id) }, padded(4, 4, 0, 0, container.NewBorder(nil, nil, lead, nil, body)))
	r.copies = []copyItem{{"Copy Title", note.Title}, {"Copy Text", note.Body}}
	return r
}

// notificationDivider is the hairline between notifications, from where
// their text starts (after the icon).
func notificationDivider() fyne.CanvasObject {
	return padded(0, 0, rowInset+20+6, 0, widget.NewSeparator())
}

// waitingLines is how many lines of its text a notification waiting to be
// acknowledged shows (others: two).
const waitingLines = 4

// clipped is quiet text wrapped to the width it's given and cut to a number
// of lines, ending in an ellipsis when there's more: a notification's text
// in its row.
func clipped(s string, lines int) fyne.CanvasObject {
	t := secondary(s)
	t.Truncation = fyne.TextTruncateEllipsis
	return container.New(&linesTallLayout{lines: lines}, t)
}

// linesTallLayout is as tall as a number of lines of text, whatever its
// content wants.
type linesTallLayout struct{ lines int }

func (l *linesTallLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objects {
		o.Move(fyne.Position{})
		o.Resize(size)
	}
}

func (l *linesTallLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	line := fyne.MeasureText("M", theme.TextSize(), fyne.TextStyle{}).Height
	return fyne.NewSize(0, float32(l.lines)*line+float32(l.lines-1)*theme.LineSpacing()+2*theme.InnerPadding())
}

// pill is a filter's capsule: filled with the accent colour while chosen,
// quiet otherwise; a tap chooses it (or, chosen, clears it).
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

// Tapped chooses it.
func (p *pill) Tapped(*fyne.PointEvent) { p.tap() }

// MouseIn shades it.
func (p *pill) MouseIn(*desktop.MouseEvent) {
	if !p.chosen {
		p.bg.FillColor = tint(theme.ColorNameForeground, 30)
		p.bg.Refresh()
	}
}

// MouseMoved does nothing: the shade stays while the pointer is in.
func (p *pill) MouseMoved(*desktop.MouseEvent) {}

// MouseOut takes the shade away.
func (p *pill) MouseOut() {
	if !p.chosen {
		p.bg.FillColor = tint(theme.ColorNameForeground, 15)
		p.bg.Refresh()
	}
}

// Cursor is the pointing hand: it's a button.
func (p *pill) Cursor() desktop.Cursor { return desktop.PointerCursor }
