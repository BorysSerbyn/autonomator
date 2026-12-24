package shell

import (
	"fmt"
	"image/color"
	"reflect"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/nav"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/ui"
)

type View interface {
	Content() fyne.CanvasObject
	Load()
}

type statusFollower interface{ Update(*contract.RunStatus) }

type rowsFollower interface{ UpdateRows([]contract.HookView) }

type wordsFollower interface{ UpdateWords([]contract.Section) }

type reviewer interface{ Review() }

type resolver interface{ Resolve() }

type runShower interface{ ShowRun(id string) }

type closer interface{ Closed() }

type barred interface{ Bar() fyne.CanvasObject }

type leaver interface{ Left() }

const SidebarWidth = 210

const wordsWait = time.Second

var missedStatus = &contract.RunStatus{Nodes: make([]contract.RunStatusNode, 1)}

type Shell struct {
	cli     cli.CLI
	follow  ui.Follow
	win     fyne.Window
	async   ui.Async
	appName string

	state   nav.State
	shown   bool
	before  *nav.State
	views   map[nav.Destination]View
	status  *contract.RunStatus
	rows    []contract.HookView
	words   []contract.Section
	updates *contract.UpdateStatus

	setupBadge string
	setupAsked int

	readingWords bool

	side         *fyne.Container
	sidebar      *fyne.Container
	sidebarShown string
	bar          *fyne.Container
	body         *fyne.Container
	root         *fyne.Container
}

func New(c cli.CLI, win fyne.Window, async ui.Async, follow ui.Follow, appName string) *Shell {
	s := &Shell{
		cli: c, win: win, async: async, follow: follow, appName: appName,
		state: nav.New(tray.AutomationsWindow), views: map[nav.Destination]View{},
		sidebar: container.NewVBox(), bar: container.NewHBox(), body: container.NewStack(),
	}
	width := canvas.NewRectangle(sidebarShade())
	width.SetMinSize(fyne.NewSize(SidebarWidth, 0))
	s.side = container.NewBorder(nil, nil, nil, widget.NewSeparator(),
		container.NewStack(width, container.NewThemeOverride(
			container.NewVScroll(container.New(layout.NewCustomPaddedLayout(10, 10, 8, 8), s.sidebar)),
			sidebarTheme{fyne.CurrentApp().Settings().Theme()})))
	main := container.NewBorder(container.NewVBox(container.New(layout.NewCustomPaddedLayout(2, 2, 6, 6), s.bar), widget.NewSeparator()), nil, nil, nil, s.body)
	s.root = container.NewBorder(nil, nil, s.side, nil, main)
	s.readWords(c.Within(wordsWait), func(work func() func()) { work()() })
	s.drawBar()
	s.drawSidebar()
	for key, move := range s.keys() {
		win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: key, Modifier: fyne.KeyModifierAlt},
			func(fyne.Shortcut) { move() })
	}
	return s
}

func (s *Shell) keys() map[fyne.KeyName]func() {
	return map[fyne.KeyName]func(){fyne.KeyLeft: s.Back, fyne.KeyRight: s.Forward}
}

func (s *Shell) Content() fyne.CanvasObject { return s.root }

func (s *Shell) State() nav.State { return s.state }

func (s *Shell) Shown() View { return s.views[s.state.Shown()] }

func (s *Shell) Show(w tray.Window) {
	d := nav.Of(w)
	if w.Kind == tray.TemplateUpdatesWindow && s.state.Shown() != d {
		s.before = nil
		if s.shown {
			before := s.state
			s.before = &before
		}
	}
	if !s.shown {
		s.navigate(d, w, func(st *nav.State) { *st = nav.Showing(d) })
		return
	}
	s.navigate(d, w, func(st *nav.State) { st.Show(d) })
}

func (s *Shell) Push(w tray.Window) {
	d := nav.Of(w)
	s.navigate(d, w, func(st *nav.State) { st.Push(d) })
}

func (s *Shell) Select(section tray.WindowKind) {
	if section == s.state.Section() && len(s.state.Path()) == 0 {
		return
	}
	d := nav.Destination{Kind: section}
	s.navigate(d, tray.Window{Kind: section}, func(st *nav.State) { st.Select(section) })
}

func (s *Shell) Back() {
	if !s.state.CanGoBack() {
		return
	}
	next := s.state
	next.Back()
	s.apply(next, nav.Destination{})
}

func (s *Shell) Forward() {
	if !s.state.CanGoForward() {
		return
	}
	next := s.state
	next.Forward()
	s.apply(next, nav.Destination{})
}

func (s *Shell) Close() {
	for _, v := range s.views {
		if c, ok := v.(closer); ok {
			c.Closed()
		}
		leave(v)
	}
}

func (s *Shell) closeTemplateUpdates() {
	if s.state.Shown().Kind != tray.TemplateUpdatesWindow {
		return
	}
	if s.before == nil {
		s.win.Close()
		return
	}
	before := *s.before
	s.before = nil
	s.apply(before, nav.Destination{})
}

func (s *Shell) Update(st *contract.RunStatus) {
	if st == nil {
		st = missedStatus
	}
	was := s.status
	s.status = st
	if st != missedStatus && (was == nil || was == missedStatus || !reflect.DeepEqual(cli.Reaching(was), cli.Reaching(st))) {
		s.readSetupBadge()
	}
	for _, v := range s.views {
		if f, ok := v.(statusFollower); ok {
			f.Update(st)
		}
	}
	s.drawSidebar()
	s.readWords(s.cli, s.async)
}

func (s *Shell) readWords(c cli.CLI, async ui.Async) {
	if s.words != nil || s.readingWords {
		return
	}
	s.readingWords = true
	async(func() func() {
		paths, err := c.Paths()
		return func() {
			s.readingWords = false
			if err != nil {
				return
			}
			s.words = paths.Sections
			for _, v := range s.views {
				if f, ok := v.(wordsFollower); ok {
					f.UpdateWords(s.words)
				}
			}
		}
	})
}

func (s *Shell) readSetupBadge() {
	s.setupAsked++
	mine := s.setupAsked
	s.async(func() func() {
		out, err := s.cli.Setup(cli.SetupFlags{})
		return func() {
			if err == nil && mine == s.setupAsked {
				s.setupBadge = out.Badge
				s.drawSidebar()
			}
		}
	})
}

func (s *Shell) UpdateRows(rows []contract.HookView) {
	s.rows = rows
	for _, v := range s.views {
		if f, ok := v.(rowsFollower); ok {
			f.UpdateRows(rows)
		}
	}
}

func (s *Shell) UpdateStatus(u *contract.UpdateStatus) {
	s.updates = u
	s.drawSidebar()
}

func (s *Shell) LoadUsage() {
	if v, ok := s.views[nav.Destination{Kind: tray.SettingsWindow}].(*ui.Settings); ok {
		v.LoadUsage()
	}
}

func (s *Shell) navigate(d nav.Destination, w tray.Window, change func(*nav.State)) {
	next := s.state
	change(&next)
	s.apply(next, d)
	s.load(d, w)
}

func (s *Shell) apply(next nav.State, except nav.Destination) {
	open := map[nav.Destination]bool{}
	for _, d := range next.Open() {
		open[d] = true
		v, kept := s.views[d]
		if !kept {
			v = s.makeView(d)
			s.views[d] = v
			if f, ok := v.(wordsFollower); ok {
				f.UpdateWords(s.words)
			}
			if f, ok := v.(statusFollower); ok && s.status != nil {
				f.Update(s.status)
			}
			if f, ok := v.(rowsFollower); ok && s.rows != nil {
				f.UpdateRows(s.rows)
			}
		}
		if d != except && (!kept || d == next.Shown()) {
			v.Load()
		}
	}
	for d, v := range s.views {
		if d != next.Shown() {
			leave(v)
		}
		if !open[d] {
			delete(s.views, d)
		}
	}
	s.state, s.shown = next, true
	s.body.Objects = []fyne.CanvasObject{s.views[next.Shown()].Content()}
	s.body.Refresh()
	title := s.appName
	if shown := next.Shown(); !shown.Root() {
		title = shown.Title() + " — " + s.appName
	}
	s.win.SetTitle(title)
	s.drawBar()
	s.drawSidebar()
}

func leave(v View) {
	if l, ok := v.(leaver); ok {
		l.Left()
	}
}

func (s *Shell) load(d nav.Destination, w tray.Window) {
	v := s.views[d]
	if v == nil {
		return
	}
	v.Load()
	if r, ok := v.(reviewer); ok && w.Review {
		r.Review()
	}
	if r, ok := v.(runShower); ok && w.Run != "" {
		r.ShowRun(w.Run)
	}
	if r, ok := v.(resolver); ok && w.Gaps {
		r.Resolve()
	}
}

func (s *Shell) deleted(d nav.Destination) {
	next := s.state
	next.Removed(d)
	s.apply(next, nav.Destination{})
	if v := s.views[nav.Destination{Kind: tray.AutomationsWindow}]; v != nil {
		v.Load()
	}
}

func (s *Shell) makeView(d nav.Destination) View {
	c, win, async := s.cli, s.win, s.async
	push := func(kind tray.WindowKind) func(string) {
		return func(name string) { s.Push(tray.Window{Kind: kind, Name: name}) }
	}
	review := func(kind tray.WindowKind) func(string) {
		return func(name string) { s.Push(tray.Window{Kind: kind, Name: name, Review: true}) }
	}
	deleted := func() { s.deleted(d) }
	switch d.Kind {
	case tray.SetupWindow:
		return ui.NewSetup(c, win, async, func(t contract.RunStatusTarget) { s.Push(clicked(contract.ClickOutput{RunStatusTarget: t})) })
	case tray.SettingsWindow:
		return ui.NewSettings(c, win, async, s.appName)
	case tray.AutomationsWindow:
		return ui.NewHooks(c, win, async, s.status, push(tray.AutomationWindow), review(tray.AutomationWindow), push(tray.StreamWindow))
	case tray.AutomationWindow:
		return ui.NewHook(c, win, async, d.Name, deleted, push(tray.StreamWindow))
	case tray.NotificationsWindow:
		return ui.NewNotifications(c, async, func(click contract.ClickOutput) { s.Push(clicked(click)) })
	case tray.StreamWindow:
		return ui.NewStream(c, win, async, d.Name, deleted, push(tray.AutomationWindow))
	case tray.TemplateUpdatesWindow:
		return ui.NewTemplateUpdates(c, async, s.closeTemplateUpdates)
	case tray.GraphWindow:
		return ui.NewGraph(s.follow, s.Push)
	}
	return ui.NewUpdates(c, async)
}

func (s *Shell) drawBar() {
	back := widget.NewButtonWithIcon("", ui.ChevronLeftIcon, s.Back)
	forward := widget.NewButtonWithIcon("", ui.ChevronRightIcon, s.Forward)
	back.Importance, forward.Importance = widget.LowImportance, widget.LowImportance
	if !s.state.CanGoBack() {
		back.Disable()
	}
	if !s.state.CanGoForward() {
		forward.Disable()
	}
	s.bar.Objects = []fyne.CanvasObject{back, forward}
	if s.state.Shown() == (nav.Destination{Kind: tray.AutomationsWindow}) {
		graph := widget.NewButtonWithIcon("", ui.GraphIcon, func() { s.Push(tray.Window{Kind: tray.GraphWindow}) })
		graph.Importance = widget.LowImportance
		s.bar.Objects = append(s.bar.Objects, layout.NewSpacer(), graph)
	}
	if v, ok := s.Shown().(barred); ok {
		s.bar.Objects = append(s.bar.Objects, layout.NewSpacer(), v.Bar())
	}
	s.bar.Refresh()
}

func (s *Shell) drawSidebar() {
	badges := map[tray.WindowKind]string{tray.SetupWindow: s.setupBadge}
	if s.updates != nil {
		badges[tray.UpdatesWindow] = s.updates.Badge
	}
	shown := fmt.Sprint(s.state.Section(), badges)
	if shown == s.sidebarShown {
		return
	}
	s.sidebarShown = shown
	var objects []fyne.CanvasObject
	for i, group := range nav.Groups {
		if i > 0 {
			objects = append(objects, container.New(layout.NewCustomPaddedLayout(6, 6, 8, 8), widget.NewSeparator()))
		}
		for _, section := range group {
			b := widget.NewButtonWithIcon(nav.Title(section), icon(section), func() { s.Select(section) })
			b.Alignment = widget.ButtonAlignLeading
			b.Importance = widget.LowImportance
			if section == s.state.Section() {
				b.Importance = widget.HighImportance
			}
			badge := badges[section]
			row := fyne.CanvasObject(b)
			if badge != "" {
				t := canvas.NewText(badge+"  ", theme.Color(theme.ColorNamePlaceHolder))
				t.TextSize = theme.CaptionTextSize()
				t.TextStyle = fyne.TextStyle{Bold: true}
				row = container.NewStack(b, container.NewHBox(layout.NewSpacer(), container.NewCenter(t)))
			}
			objects = append(objects, row)
		}
	}
	s.sidebar.Objects = objects
	s.sidebar.Refresh()
}

func icon(section tray.WindowKind) fyne.Resource {
	switch section {
	case tray.AutomationsWindow:
		return ui.ClockIcon
	case tray.NotificationsWindow:
		return ui.BellIcon
	case tray.SetupWindow:
		return ui.ChecklistIcon
	case tray.SettingsWindow:
		return theme.SettingsIcon()
	}
	return ui.DownloadCircleIcon
}

func sidebarShade() color.Color {
	r, g, b, _ := theme.Color(theme.ColorNameForeground).RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 8}
}

type sidebarTheme struct{ fyne.Theme }

func (t sidebarTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNamePrimary:
		r, g, b, _ := t.Theme.Color(theme.ColorNamePrimary, v).RGBA()
		return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 0x30}
	case theme.ColorNameForegroundOnPrimary:
		return t.Theme.Color(theme.ColorNamePrimary, v)
	}
	return t.Theme.Color(n, v)
}

func (t sidebarTheme) Size(n fyne.ThemeSizeName) float32 {
	if n == theme.SizeNameInnerPadding {
		return 7
	}
	return t.Theme.Size(n)
}

func clicked(click contract.ClickOutput) tray.Window {
	if a := tray.Target(click.RunStatusTarget); a.Kind == tray.ShowWindow {
		return a.Window
	}
	return tray.Window{Kind: tray.AutomationsWindow}
}
