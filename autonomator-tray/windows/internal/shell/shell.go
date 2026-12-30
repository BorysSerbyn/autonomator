package shell

import (
	"fmt"
	"image/color"
	"slices"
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

type remotesShower interface{ ShowRemotes() }

type closer interface{ Closed() }

type stepped interface {
	CanStep(back bool) bool
	Step(back bool)
}

type barred interface{ Bar() fyne.CanvasObject }

type leaver interface{ Left() }

type page struct {
	View
	at     nav.Destination
	reveal *ui.Reveal
}

const SidebarWidth = 210

const wordsWait = time.Second

var missedStatus = &contract.RunStatus{Nodes: make([]contract.RunStatusNode, 1)}

type Shell struct {
	cli     cli.CLI
	follow  ui.Follow
	win     fyne.Window
	async   ui.Async
	after   ui.After
	appName string

	drawnPages DrawnPages

	state   nav.State
	shown   bool
	before  *nav.State
	pages   map[nav.Destination]*page
	drawn   *page
	status  *contract.RunStatus
	rows    []contract.HookView
	words   []contract.Section
	updates *contract.UpdateStatus

	listedPages []contract.Page

	unheard []func()

	setupBadge string

	readingWords bool

	side         *fyne.Container
	sidebar      *fyne.Container
	sidebarShown string
	bar          *fyne.Container
	body         *fyne.Container
	root         *fyne.Container
}

func New(c cli.CLI, win fyne.Window, async ui.Async, after ui.After, follow ui.Follow, appName string, drawnPages DrawnPages) *Shell {
	s := &Shell{
		cli: c, win: win, async: async, after: after, follow: follow, appName: appName, drawnPages: drawnPages,
		state: nav.New(nav.Destination{Kind: tray.AutomationsWindow}), pages: map[nav.Destination]*page{},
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

func (s *Shell) Shown() View { return s.pages[s.state.Shown()].View }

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
		s.navigate(w, func(st *nav.State) { *st = nav.Showing(d) })
		return
	}
	s.navigate(w, func(st *nav.State) { st.Show(d) })
}

func (s *Shell) Push(w tray.Window) {
	s.navigate(w, func(st *nav.State) { st.Push(nav.Of(w)) })
}

func (s *Shell) Select(section nav.Destination) {
	if section == s.state.Section() && len(s.state.Path()) == 0 {
		return
	}
	s.navigate(tray.Window{}, func(st *nav.State) { st.Select(section) })
}

func (s *Shell) canStep(back bool) (stepped, bool) {
	if s.drawn == nil || s.drawn.at != s.state.Shown() {
		return nil, false
	}
	v, ok := s.drawn.View.(stepped)
	return v, ok && v.CanStep(back)
}

func (s *Shell) Back() {
	if v, can := s.canStep(true); can {
		v.Step(true)
		return
	}
	if !s.state.CanGoBack() {
		return
	}
	next := s.state
	next.Back()
	s.apply(next)
}

func (s *Shell) Forward() {
	if v, can := s.canStep(false); can {
		v.Step(false)
		return
	}
	if !s.state.CanGoForward() {
		return
	}
	next := s.state
	next.Forward()
	s.apply(next)
}

func (s *Shell) Close() {
	for _, p := range s.pages {
		if c, ok := p.View.(closer); ok {
			c.Closed()
		}
		leave(p)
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
	s.apply(before)
}

func (s *Shell) Update(st *contract.RunStatus) {
	if st == nil {
		st = missedStatus
	}
	s.status = st
	if st.ValidUntil != nil {
		s.list(st.Pages)
	}
	for _, p := range s.pages {
		if f, ok := p.View.(statusFollower); ok {
			p.reveal.Hold(func() { f.Update(st) })
		}
	}
	s.hear()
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
			s.list(paths.Pages)
			s.drawSidebar()
			for _, p := range s.pages {
				if f, ok := p.View.(wordsFollower); ok {
					f.UpdateWords(s.words)
				}
			}
		}
	})
}

func (s *Shell) list(pages []contract.Page) {
	s.listedPages = pages
	if !s.shown {
		return
	}
	next := s.state
	if next.Listed(func(id string) bool {
		return slices.ContainsFunc(pages, func(p contract.Page) bool { return p.ID == id })
	}) {
		s.apply(next)
	}
}

func (s *Shell) UpdateSetup(out *contract.SetupOutput) {
	s.setupBadge = out.Badge
	s.drawSidebar()
}

func (s *Shell) UpdateRows(rows []contract.HookView) {
	s.rows = rows
	for _, p := range s.pages {
		if f, ok := p.View.(rowsFollower); ok {
			p.reveal.Hold(func() { f.UpdateRows(rows) })
		}
	}
	s.hear()
}

func (s *Shell) heard() bool { return s.status != nil && s.rows != nil }

func (s *Shell) hear() {
	if !s.heard() {
		return
	}
	for _, come := range s.unheard {
		come()
	}
	s.unheard = nil
}

func (s *Shell) UpdateStatus(u *contract.UpdateStatus) {
	s.updates = u
	s.drawSidebar()
}

func (s *Shell) navigate(w tray.Window, change func(*nav.State)) {
	next := s.state
	change(&next)
	s.move(next, w)
}

func (s *Shell) apply(next nav.State) { s.move(next, tray.Window{}) }

func (s *Shell) move(next nav.State, w tray.Window) {
	open := map[nav.Destination]bool{}
	for _, d := range next.Open() {
		open[d] = true
		if s.pages[d] == nil {
			s.pages[d] = s.makePage(d)
		}
	}
	turned := !s.shown || next.Shown() != s.state.Shown()
	for d, p := range s.pages {
		if d != next.Shown() {
			leave(p)
		}
		if !open[d] {
			delete(s.pages, d)
		}
	}
	s.state, s.shown = next, true
	title := s.appName
	if shown := next.Shown(); !shown.Root() {
		title = shown.Title() + " — " + s.appName
	}
	s.win.SetTitle(title)
	s.drawSidebar()
	shown := s.pages[next.Shown()]
	if !turned {
		shown.load(w)
		s.drawBar()
		return
	}
	s.body.Add(newShield())
	s.drawBar()
	shown.reveal.Visit(func() {
		if _, ok := shown.View.(rowsFollower); ok && !s.heard() {
			s.unheard = append(s.unheard, shown.reveal.Expect())
		}
		shown.load(w)
	})
}

func (s *Shell) draw(p *page, whole bool) {
	s.drawn = nil
	content := ui.Reading()
	if whole {
		s.drawn, content = p, p.Content()
	}
	s.body.Objects = []fyne.CanvasObject{container.NewHScroll(content)}
	s.body.Refresh()
	s.drawBar()
}

func leave(p *page) {
	p.reveal.Leave()
	if l, ok := p.View.(leaver); ok {
		l.Left()
	}
}

func (p *page) load(w tray.Window) {
	p.Load()
	if r, ok := p.View.(runShower); ok && w.Run != "" {
		r.ShowRun(w.Run)
	}
	if r, ok := p.View.(remotesShower); ok && w.Remotes {
		r.ShowRemotes()
	}
	if r, ok := p.View.(reviewer); ok && w.Review {
		p.reveal.Then(r.Review)
	}
	if r, ok := p.View.(resolver); ok && w.Gaps {
		p.reveal.Then(r.Resolve)
	}
}

func (s *Shell) deleted(d nav.Destination) {
	next := s.state
	next.Removed(d)
	s.apply(next)
}

func (s *Shell) makePage(d nav.Destination) *page {
	p := &page{at: d}
	p.reveal = ui.NewReveal(s.after, func(whole bool) { s.draw(p, whole) })
	p.View = s.makeView(d, p.reveal)
	if f, ok := p.View.(wordsFollower); ok {
		f.UpdateWords(s.words)
	}
	if f, ok := p.View.(statusFollower); ok && s.status != nil {
		f.Update(s.status)
	}
	if f, ok := p.View.(rowsFollower); ok && s.rows != nil {
		f.UpdateRows(s.rows)
	}
	return p
}

func (s *Shell) makeView(d nav.Destination, reveal *ui.Reveal) View {
	c, win := s.cli, s.win
	async, aside, follow := reveal.Async(s.async), reveal.Aside(s.async), reveal.Follow(s.follow)
	push := func(kind tray.WindowKind) func(string) {
		return func(name string) { s.Push(tray.Window{Kind: kind, Name: name}) }
	}
	review := func(kind tray.WindowKind) func(string) {
		return func(name string) { s.Push(tray.Window{Kind: kind, Name: name, Review: true}) }
	}
	deleted := func() { s.deleted(d) }
	switch d.Kind {
	case tray.SetupWindow:
		return ui.NewSetup(c, win, follow, async, func(t contract.RunStatusTarget) { s.Push(clicked(contract.ClickOutput{RunStatusTarget: t})) })
	case tray.SettingsWindow:
		return ui.NewSettings(c, win, follow, async, aside, s.appName)
	case tray.AutomationsWindow:
		return ui.NewHooks(c, win, async, reveal.FollowAside(s.follow), s.status, push(tray.AutomationWindow), review(tray.AutomationWindow), push(tray.StreamWindow))
	case tray.AutomationWindow:
		return ui.NewHook(c, win, async, d.Name, deleted, push(tray.StreamWindow), func() { s.Push(tray.Window{Kind: tray.SettingsWindow}) })
	case tray.NotificationsWindow:
		return ui.NewNotifications(c, follow, async, func(click contract.ClickOutput) { s.Push(clicked(click)) })
	case tray.StreamWindow:
		return ui.NewStream(c, win, async, d.Name, deleted, push(tray.AutomationWindow))
	case tray.TemplateUpdatesWindow:
		return ui.NewTemplateUpdates(c, async, s.closeTemplateUpdates)
	case tray.GraphWindow:
		return ui.NewGraph(follow, s.Push, s.drawBar)
	case tray.PageWindow:
		return s.drawnPages.view(d.Name)
	}
	return ui.NewUpdates(c, follow, async, aside)
}

func (s *Shell) drawBar() {
	back := widget.NewButtonWithIcon("", ui.ChevronLeftIcon, s.Back)
	forward := widget.NewButtonWithIcon("", ui.ChevronRightIcon, s.Forward)
	back.Importance, forward.Importance = widget.LowImportance, widget.LowImportance
	if _, within := s.canStep(true); !within && !s.state.CanGoBack() {
		back.Disable()
	}
	if _, within := s.canStep(false); !within && !s.state.CanGoForward() {
		forward.Disable()
	}
	s.bar.Objects = []fyne.CanvasObject{back, forward}
	if own := s.pageBar(); own != nil {
		if s.drawn.at != s.state.Shown() {
			own = container.NewStack(own, newShield())
		}
		s.bar.Objects = append(s.bar.Objects, layout.NewSpacer(), own)
	}
	s.bar.Refresh()
}

func (s *Shell) pageBar() fyne.CanvasObject {
	if s.drawn == nil {
		return nil
	}
	if s.drawn.at == (nav.Destination{Kind: tray.AutomationsWindow}) {
		graph := widget.NewButtonWithIcon("", ui.GraphIcon, func() { s.Push(tray.Window{Kind: tray.GraphWindow}) })
		graph.Importance = widget.LowImportance
		return graph
	}
	if v, ok := s.drawn.View.(barred); ok {
		return v.Bar()
	}
	return nil
}

func (s *Shell) drawSidebar() {
	badges := map[nav.Destination]string{{Kind: tray.SetupWindow}: s.setupBadge}
	if s.updates != nil {
		badges[nav.Destination{Kind: tray.UpdatesWindow}] = s.updates.Badge
	}
	shown := fmt.Sprint(s.state.Section(), badges, s.listedPages)
	if shown == s.sidebarShown {
		return
	}
	s.sidebarShown = shown
	var objects []fyne.CanvasObject
	for i, group := range s.sidebarGroups() {
		if i > 0 {
			objects = append(objects, container.New(layout.NewCustomPaddedLayout(6, 6, 8, 8), widget.NewSeparator()))
		}
		for _, item := range group {
			section := item.opens
			b := widget.NewButtonWithIcon(item.title, item.icon, func() { s.Select(section) })
			b.Alignment = widget.ButtonAlignLeading
			b.Importance = widget.LowImportance
			badgeColor := theme.ColorNamePlaceHolder
			if section == s.state.Section() {
				b.Importance = widget.HighImportance
				badgeColor = theme.ColorNameForegroundOnPrimary
			}
			badge := badges[section]
			row := fyne.CanvasObject(b)
			if badge != "" {
				t := canvas.NewText(badge+"  ", theme.Color(badgeColor))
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

type sidebarItem struct {
	opens nav.Destination
	title string
	icon  fyne.Resource
}

func (s *Shell) sidebarGroups() [][]sidebarItem {
	var groups [][]sidebarItem
	if len(s.listedPages) > 0 {
		var own []sidebarItem
		for _, p := range s.listedPages {
			own = append(own, sidebarItem{nav.Destination{Kind: tray.PageWindow, Name: p.ID}, p.Title, ui.NamedIcon(p.Icon)})
		}
		groups = append(groups, own)
	}
	for _, sections := range nav.Groups {
		var group []sidebarItem
		for _, section := range sections {
			group = append(group, sidebarItem{section, section.Title(), icon(section.Kind)})
		}
		groups = append(groups, group)
	}
	return groups
}

func icon(section tray.WindowKind) fyne.Resource {
	switch section {
	case tray.AutomationsWindow:
		return ui.BoltIcon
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
