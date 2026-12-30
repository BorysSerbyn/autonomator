package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	waitingForBrowser = "Waiting for your browser…"
	checkingLabel     = "Checking…"
)

type providers struct {
	cli     cli.CLI
	win     fyne.Window
	async   Async
	aside   Async
	resized func()

	view     *fyne.Container
	list     []contract.ProviderView
	read     bool
	unlisted string
	offers   []contract.ProviderOfferView
	open     map[string]bool
	working  map[string]string
	errors   map[string]string
}

func newProviders(c cli.CLI, win fyne.Window, async, aside Async, resized func()) *providers {
	return &providers{cli: c, win: win, async: async, aside: aside, resized: resized, view: container.NewStack(),
		open: map[string]bool{}, working: map[string]string{}, errors: map[string]string{}}
}

func (p *providers) followed(line []byte) {
	list, err := cli.Parse[[]contract.ProviderView](line)
	p.unlisted = errText(err)
	if err == nil {
		p.list, p.read = list, true
		if len(list) == 0 {
			p.readOffers()
		}
	}
	if !typing(p.win) {
		p.draw()
	}
}

func (p *providers) readOffers() {
	p.aside(func() func() {
		offers, err := p.cli.ProvidersOffers()
		return func() {
			p.offers, p.unlisted = offers, errText(err)
			p.draw()
		}
	})
}

func (p *providers) run(of, waiting string, work func() error) {
	if waiting != "" {
		p.working[of] = waiting
		p.draw()
	}
	p.async(func() func() {
		err := work()
		return func() {
			failedBefore := p.errors[of] != ""
			delete(p.working, of)
			delete(p.errors, of)
			if err != nil {
				p.errors[of] = err.Error()
			}
			if waiting != "" || failedBefore || err != nil {
				p.draw()
			}
		}
	})
}

func (p *providers) take(name string, a contract.Action) {
	waiting := map[string]string{"sign-in": waitingForBrowser, "check": checkingLabel}[a.Name]
	p.run(name, waiting, func() error { return p.cli.Take(nil, a) })
}

func (p *providers) add() { newAddProvider(p).choose() }

func (p *providers) draw() {
	p.view.Objects = []fyne.CanvasObject{card(false, p.rows()...)}
	p.resized()
}

func (p *providers) rows() []fyne.CanvasObject {
	var buttons []fyne.CanvasObject
	if len(p.list) > 0 {
		check := widget.NewButton("Check", func() {
			p.run("", checkingLabel, func() error {
				_, err := p.cli.ProvidersCheck("")
				return err
			})
		})
		if p.working[""] != "" {
			check.SetText(checkingLabel)
			check.Disable()
		}
		buttons = []fyne.CanvasObject{check, widget.NewButton("Add…", p.add)}
	}
	rows := []fyne.CanvasObject{padded(4, 4, 0, 0, iconTitle(chipIcon, "Providers", buttons...))}
	for _, problem := range []string{p.unlisted, p.errors[""]} {
		if problem != "" {
			rows = append(rows, inset(errorRow(problem)))
		}
	}
	switch {
	case len(p.list) > 0:
		for _, is := range p.list {
			rows = append(rows, divider(), p.row(is))
		}
		rows = append(rows, divider(), inset(secondary("Each automation runs on the first provider in its own list that's enabled here. "+
			"A problem doesn't move it to the next one; disabling the provider does.")))
	case p.read:
		rows = append(rows, p.noneSetUp()...)
	case p.unlisted == "":
		rows = append(rows, divider(), inset(container.NewHBox(spinner(), secondaryLine("Reading providers…"))))
	}
	return rows
}

func (p *providers) noneSetUp() []fyne.CanvasObject {
	title := heading("Add what your prompts run on", false)
	rows := []fyne.CanvasObject{divider(), inset(padded(0, 0, 8, 0, besideFirst(healthDot("attention", false, 10), title,
		lines(title, secondary("Prompts need a provider. Programs run without one.")))))}
	if p.unlisted != "" {
		return rows
	}
	if len(p.offers) == 0 {
		return append(rows, divider(), inset(container.NewHBox(spinner(), secondaryLine("Looking at what's here…"))))
	}
	rows = append(rows, offerRows(p.offers, func(o contract.ProviderOfferView) { newAddProvider(p).ask(o) })...)
	return append(rows, divider(), inset(secondary("You can add several. Each automation runs on the first one in its own list that's set up here.")))
}

func (p *providers) row(is contract.ProviderView) fyne.CanvasObject {
	title := widget.NewLabelWithStyle(is.Title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameSubHeadingText
	about := secondary(is.Subtitle)
	first := container.NewHBox(title)
	if !is.Enabled {
		title.Importance = widget.LowImportance
		first.Add(tag("Disabled", ""))
	}
	about.Truncation, about.Wrapping = fyne.TextTruncateEllipsis, fyne.TextWrapOff
	words := besideFirst(healthDot(is.Health, false, 10), first, lines(first, about))
	line := newDisclosure(p.open[is.Name], true, func() {
		p.open[is.Name] = !p.open[is.Name]
		p.draw()
	}, container.NewBorder(nil, nil, nil, usageInBrief(is.Usage), words))
	line.first = first

	rows := []fyne.CanvasObject{container.NewBorder(nil, nil, nil, padded(0, 0, 0, rowInset-8, container.NewCenter(p.toggle(is))), line)}
	var said []fyne.CanvasObject
	for _, problem := range is.Problems {
		said = append(said, p.problem(is, problem))
	}
	if err := p.errors[is.Name]; err != "" {
		said = append(said, errorRow(err))
	}
	if len(said) > 0 {
		rows = append(rows, padded(-6, 6, 50, rowInset-8, container.New(&stackLayout{}, said...)))
	}
	if p.open[is.Name] {
		rows = append(rows, padded(2, 10, 34, 10, p.inside(is)))
	}
	return container.New(&stackLayout{}, rows...)
}

func usageInBrief(u *contract.ProviderUsage) fyne.CanvasObject {
	if u == nil || u.Percent == nil {
		return container.NewHBox()
	}
	share := *u.Percent / 100
	var tick *float64
	if u.LimitPercent != nil {
		limit := *u.LimitPercent / 100
		tick = &limit
	}
	said := widget.NewRichText(&widget.TextSegment{Text: u.Text, Style: widget.RichTextStyle{ColorName: theme.ColorNamePlaceHolder, SizeName: captionSize, Inline: true}})
	return container.NewCenter(fixedWidth(170, container.New(layout.NewCustomPaddedVBoxLayout(-3),
		padded(0, 0, theme.InnerPadding(), theme.InnerPadding(), newUsageBar(&share, tick, u.Over)), said)))
}

func (p *providers) toggle(is contract.ProviderView) fyne.CanvasObject {
	way := "disable"
	if !is.Enabled {
		way = "enable"
	}
	a, can := cli.Find(is.Actions, way)
	on := widget.NewCheck("", nil)
	on.Checked = is.Enabled
	on.OnChanged = func(bool) {
		on.Disable()
		p.sure(a, nil, func() { p.take(is.Name, a) })
	}
	if !can || p.working[is.Name] != "" {
		on.Disable()
	}
	return on
}

func (p *providers) sure(a contract.Action, instead *contract.Action, yes func()) {
	if a.Confirm == nil {
		yes()
		return
	}
	var d *dialog.CustomDialog
	answered := false
	answer := func(label string, does func()) *widget.Button {
		return widget.NewButton(label, func() {
			answered = true
			d.Hide()
			does()
		})
	}
	does := answer(strings.TrimSuffix(a.Label, "…"), yes)
	buttons := []fyne.CanvasObject{widget.NewButton("Cancel", func() { d.Hide() }), does}
	does.Importance = widget.HighImportance
	if a.Name == "remove" {
		does.Importance = widget.DangerImportance
	}
	if instead != nil {
		buttons = append([]fyne.CanvasObject{answer(instead.Label+" Instead", func() { p.take(instead.Command[len(instead.Command)-1], *instead) })}, buttons...)
	}
	d = dialog.NewCustomWithoutButtons(a.Confirm.Title, fixedWidth(420, text(a.Confirm.Text)), p.win)
	d.SetButtons(buttons)
	d.SetOnClosed(func() {
		if !answered {
			p.draw()
		}
	})
	d.Show()
}

func (p *providers) problem(of contract.ProviderView, is contract.SetupProblem) fyne.CanvasObject {
	words := lines(text(is.Text))
	if is.Fix != "" {
		words.Add(secondary(is.Fix))
	}
	right := container.NewHBox()
	for _, a := range is.Actions {
		if a.Setting == "" {
			right.Add(container.NewCenter(p.button(of.Name, a)))
		}
	}
	right.Add(container.NewCenter(copyButton(is.Text)))
	return container.NewBorder(nil, nil, nil, container.NewCenter(right), words)
}

func (p *providers) button(name string, a contract.Action) *widget.Button {
	b := widget.NewButton(a.Label, func() { p.take(name, a) })
	if waiting := p.working[name]; waiting != "" {
		b.Disable()
		if (a.Name == "sign-in") == (waiting == waitingForBrowser) {
			b.SetText(waiting)
		}
	}
	return b
}

func (p *providers) inside(is contract.ProviderView) fyne.CanvasObject {
	var used, first, rest []fyne.CanvasObject
	if is.Usage != nil {
		used = append(used, reportRows(&is.Usage.Report)...)
	}
	for _, s := range is.Settings {
		row := settingRow(p.win, s, p.errors[s.Key], false, func(v string) { p.set(s.Key, v) }, func() { p.reset(s.Key) })
		switch {
		case s.OfUsage:
			used = append(used, row)
		case s.Needed:
			first = append(first, row)
		default:
			rest = append(rest, row)
		}
	}
	if is.Usage != nil && is.Usage.Report.TitleInBody {
		rest = append(rest, noLimitRow(is.Usage.Text))
	}
	box := container.New(layout.NewCustomPaddedVBoxLayout(10))
	if len(used) > 0 {
		box.Add(dividedCard(used))
	}
	box.Add(dividedCard(append(append(first, p.signIn(is)), rest...)))
	if remove, can := cli.Find(is.Actions, "remove"); can {
		var instead *contract.Action
		if disable, on := cli.Find(is.Actions, "disable"); on {
			instead = &disable
		}
		box.Add(right(widget.NewButton(remove.Label, func() { p.sure(remove, instead, func() { p.take(is.Name, remove) }) })))
	}
	return box
}

func noLimitRow(why string) fyne.CanvasObject {
	return controlRow(lines(widget.NewLabel("Usage limit"), secondary(why)), quiet("None"))
}

func (p *providers) signIn(is contract.ProviderView) fyne.CanvasObject {
	controls := []fyne.CanvasObject{quiet(is.SignIn.State)}
	for _, a := range is.SignIn.Actions {
		controls = append(controls, p.button(is.Name, a))
	}
	return controlRow(lines(widget.NewLabel(is.SignIn.Title), secondary(is.SignIn.Note)), controls...)
}

func (p *providers) set(key, value string) {
	p.run(key, "", func() error {
		_, err := p.cli.SettingsSet(key, value)
		return err
	})
}

func (p *providers) reset(key string) {
	p.run(key, "", func() error {
		_, err := p.cli.SettingsReset(key)
		return err
	})
}

func inset(o fyne.CanvasObject) fyne.CanvasObject {
	return padded(4, 4, rowInset-8, rowInset-8, o)
}

func dividedCard(rows []fyne.CanvasObject) fyne.CanvasObject {
	var objects []fyne.CanvasObject
	for i, row := range rows {
		if i > 0 {
			objects = append(objects, divider())
		}
		objects = append(objects, row)
	}
	return card(true, objects...)
}

func iconTitle(icon fyne.Resource, title string, trailing ...fyne.CanvasObject) fyne.CanvasObject {
	right := container.NewHBox()
	for _, t := range trailing {
		right.Add(container.NewCenter(t))
	}
	return padded(0, 0, rowInset, rowInset-8, container.NewBorder(nil, nil, container.NewCenter(sized(18, widget.NewIcon(icon))), right, heading(title, false)))
}
