package ui

import (
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const addProviderWidth = 560

type addProvider struct {
	providers *providers
	cli       cli.CLI
	win       fyne.Window
	async     Async

	offers []contract.ProviderOfferView
	of     *contract.ProviderOfferView

	name, url *widget.Entry
	named     bool
	tried     *contract.ServerTriedView
	answers   map[string]string

	working string
	problem string

	dialog *dialog.CustomDialog
	body   *fyne.Container
	addB   *widget.Button
}

func newAddProvider(p *providers) *addProvider {
	return &addProvider{providers: p, cli: p.cli, win: p.win, async: p.async}
}

func (a *addProvider) turn(title string) {
	if a.dialog != nil {
		a.dialog.Hide()
	}
	a.body = container.NewVBox()
	a.dialog = dialog.NewCustomWithoutButtons(title, fixedWidth(addProviderWidth, a.body), a.win)
	a.draw()
	a.dialog.Show()
}

func (a *addProvider) choose() {
	a.of = nil
	a.turn("Add a provider")
	a.look()
}

func (a *addProvider) look() {
	a.async(func() func() {
		offers, err := a.cli.ProvidersOffers()
		return func() {
			a.offers, a.problem = offers, errText(err)
			if a.of != nil {
				if i := slices.IndexFunc(offers, func(o contract.ProviderOfferView) bool { return o.Title == a.of.Title }); i >= 0 {
					a.of = &offers[i]
				}
			}
			a.draw()
		}
	})
}

func (a *addProvider) ask(o contract.ProviderOfferView) {
	a.of, a.named, a.tried, a.problem, a.answers = &o, false, nil, "", map[string]string{}
	a.name, a.url = widget.NewEntry(), widget.NewEntry()
	a.name.SetText(o.Name)
	a.url.SetText(o.URL)
	a.url.SetPlaceHolder("https://api.openai.com/v1")
	a.addB = widget.NewButton("Add", a.add)
	a.addB.Importance = widget.HighImportance
	a.name.OnChanged = func(string) {
		a.named = true
		enableIf(a.addB, a.ready())
	}
	a.url.OnChanged = func(string) {
		if a.tried != nil {
			a.tried = nil
			a.draw()
		}
		enableIf(a.addB, a.ready())
	}
	a.name.OnSubmitted = func(string) { a.add() }
	a.url.OnSubmitted = func(string) { a.try() }
	title := o.Title
	if o.AsksURL {
		title = "a server"
	}
	a.turn("Add " + title)
	switch {
	case o.AsksURL:
		a.win.Canvas().Focus(a.url)
	case a.isAServer():
		a.try()
	}
}

func (a *addProvider) isAServer() bool {
	return a.of.AsksURL || slices.ContainsFunc(a.of.Settings, func(s contract.ProviderSetting) bool { return s.Needed })
}

func (a *addProvider) hasAName() bool { return a.of.AsksURL || a.of.URL != "" }

func (a *addProvider) ready() bool {
	return a.working == "" && (!a.hasAName() || strings.TrimSpace(a.name.Text) != "") && (!a.isAServer() || a.tried != nil)
}

func (a *addProvider) try() {
	url := strings.TrimSpace(a.url.Text)
	if url == "" || a.working != "" {
		return
	}
	var flags cli.ProvidersTryFlags
	if a.named || a.of.Name != "" {
		flags.Name = strings.TrimSpace(a.name.Text)
	}
	a.busy(checkingLabel, func() func() {
		tried, err := a.cli.ProvidersTry(url, flags)
		return func() {
			a.problem = errText(err)
			if err != nil {
				return
			}
			a.tried = &tried
			if !a.named {
				a.name.SetText(tried.Name)
				a.named = false
			}
		}
	})
}

func (a *addProvider) busy(label string, work func() func()) {
	a.working, a.problem = label, ""
	a.draw()
	a.async(func() func() {
		done := work()
		return func() {
			a.working = ""
			done()
			a.draw()
		}
	})
}

func (a *addProvider) signIn() {
	in := *a.of.SignIn
	a.busy(waitingForBrowser, func() func() {
		err := a.cli.Take(nil, in)
		return func() {
			a.problem = errText(err)
			a.look()
		}
	})
}

func (a *addProvider) settings() []contract.ProviderSetting {
	all := a.of.Settings
	if a.isAServer() {
		all = nil
		if a.tried != nil {
			all = a.tried.Settings
		}
	}
	return slices.DeleteFunc(slices.Clone(all), func(s contract.ProviderSetting) bool { return s.AskedAs == "" })
}

func (a *addProvider) answer(s contract.ProviderSetting) string {
	if given, ok := a.answers[s.AskedAs]; ok {
		return given
	}
	return s.ValueText
}

func (a *addProvider) needsKey() bool { return a.of.NeedsKey || a.tried != nil && a.tried.NeedsKey }

func (a *addProvider) add() {
	if !a.ready() {
		return
	}
	command := slices.Clone(a.of.Add)
	if a.hasAName() {
		command = []string{"providers", "add", strings.TrimSpace(a.name.Text), strings.TrimSpace(a.url.Text)}
	}
	for _, s := range a.settings() {
		if v := a.answer(s); v != s.DefaultText {
			command = append(command, s.AskedAs, v)
		}
	}
	needsKey := a.needsKey()
	a.busy("Adding…", func() func() {
		var added contract.ProviderView
		err := a.cli.Take(&added, contract.Action{Name: "add", Command: command})
		return func() {
			if a.problem = errText(err); err != nil {
				return
			}
			a.dialog.Hide()
			if in, can := cli.Find(added.SignIn.Actions, "sign-in"); needsKey && can {
				a.providers.take(added.Name, in)
			}
		}
	})
}

func (a *addProvider) draw() {
	cancel := widget.NewButton("Cancel", a.dialog.Hide)
	if a.of == nil {
		a.body.Objects = a.list()
		a.dialog.SetButtons([]fyne.CanvasObject{cancel})
	} else {
		a.body.Objects = a.form()
		a.addB.SetText("Add")
		if a.working != "" && a.working != checkingLabel && a.working != waitingForBrowser {
			a.addB.SetText(a.working)
		}
		enableIf(a.addB, a.ready())
		a.dialog.SetButtons([]fyne.CanvasObject{widget.NewButton("Back", a.choose), cancel, a.addB})
	}
	a.body.Resize(fyne.NewSize(addProviderWidth, a.body.MinSize().Height))
	a.body.Refresh()
	a.dialog.Resize(a.dialog.MinSize())
}

func (a *addProvider) list() []fyne.CanvasObject {
	if a.problem != "" {
		return []fyne.CanvasObject{errorRow(a.problem)}
	}
	if a.offers == nil {
		return []fyne.CanvasObject{container.NewHBox(spinner(), secondaryLine("Looking at what's here…"))}
	}
	return []fyne.CanvasObject{card(true, offerRows(a.offers, a.ask)[1:]...)}
}

func offerRows(offers []contract.ProviderOfferView, ask func(contract.ProviderOfferView)) []fyne.CanvasObject {
	first := slices.IndexFunc(offers, func(o contract.ProviderOfferView) bool { return o.CanAdd && o.Ready })
	var rows []fyne.CanvasObject
	for i, o := range offers {
		title := container.NewHBox(widget.NewLabelWithStyle(o.Title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		if o.Experimental {
			title.Add(tag("Experimental", ""))
		}
		state := secondaryLine(o.State)
		if o.Ready && o.CanAdd {
			state = widget.NewRichText(&widget.TextSegment{Text: o.State, Style: widget.RichTextStyle{ColorName: theme.ColorNameSuccess, Inline: true}})
		}
		controls := []fyne.CanvasObject{state}
		if o.CanAdd {
			add := widget.NewButton("Add…", func() { ask(o) })
			if i == first {
				add.Importance = widget.HighImportance
			}
			controls = append(controls, add)
		}
		rows = append(rows, divider(), controlRow(lines(title, secondary(o.About)), controls...))
	}
	return rows
}

func (a *addProvider) form() []fyne.CanvasObject {
	entries := func(on bool) {
		for _, e := range []*widget.Entry{a.name, a.url} {
			if on {
				e.Enable()
			} else {
				e.Disable()
			}
		}
	}
	entries(a.working == "")
	field := func(label, about string, e fyne.CanvasObject, more ...fyne.CanvasObject) fyne.CanvasObject {
		words := lines(widget.NewLabel(label))
		if about != "" {
			words.Add(secondary(about))
		}
		return controlRow(words, append([]fyne.CanvasObject{e}, more...)...)
	}
	var rows []fyne.CanvasObject
	if a.isAServer() {
		check := widget.NewButton("Check", a.try)
		if a.tried != nil {
			check.SetText("Check Again")
		}
		if a.working != "" {
			check.SetText(a.working)
			check.Disable()
		}
		rows = append(rows, field("URL", "", fixedWidth(270, a.url), check))
		if a.tried != nil {
			rows = append(rows, a.found(a.tried.Answers && !a.tried.NeedsKey, a.tried.Text, ""))
		}
	} else if !a.of.NeedsKey {
		var in []fyne.CanvasObject
		if a.of.SignIn != nil {
			b := widget.NewButton(a.of.SignIn.Label, a.signIn)
			if a.working != "" {
				b.Disable()
				if a.working == waitingForBrowser {
					b.SetText(a.working)
				}
			}
			in = append(in, b)
		}
		rows = append(rows, a.found(a.of.Ready, a.of.State, a.of.About, in...))
	}
	var budgets []fyne.CanvasObject
	for _, s := range a.settings() {
		shown := s
		shown.ValueText = a.answer(s)
		row := settingRow(a.win, shown, "", a.working != "", func(v string) { a.answers[s.AskedAs] = v }, nil)
		if a.hasAName() && s.OfUsage {
			budgets = append(budgets, row)
		} else {
			rows = append(rows, row)
		}
	}
	if a.of.NoLimit != "" {
		rows = append(rows, noLimitRow(a.of.NoLimit))
	}
	var who []fyne.CanvasObject
	if a.hasAName() && (a.tried != nil || !a.isAServer()) {
		name := field("Name", "Automations list it by this name.", fixedWidth(200, a.name))
		if a.tried != nil && a.tried.NameProblem != "" && a.name.Text == a.tried.Name {
			name = container.New(&stackLayout{}, name, padded(-8, 0, rowInset-8, rowInset-8, errorRow(a.tried.NameProblem)))
		}
		who = append(who, name)
		if a.needsKey() {
			who = append(who, inset(lines(widget.NewLabel("Key"), secondary("Add opens a page in your browser to enter it. It's kept in your keyring."))))
		}
	}
	objects := []fyne.CanvasObject{}
	if a.of.Experimental {
		objects = append(objects, padded(0, 4, 0, 0, container.NewHBox(tag("Experimental", ""))))
	}
	for _, group := range [][]fyne.CanvasObject{rows, who, budgets} {
		if len(group) > 0 {
			objects = append(objects, dividedCard(group))
		}
	}
	if a.problem != "" {
		objects = append(objects, errorRow(a.problem))
	}
	return objects
}

func (a *addProvider) found(good bool, says, about string, trailing ...fyne.CanvasObject) fyne.CanvasObject {
	mark := healthDot("attention", false, 10)
	if good {
		mark = sized(theme.IconInlineSize(), widget.NewIcon(theme.NewSuccessThemedResource(theme.ConfirmIcon())))
	}
	first := text(says)
	words := lines(first)
	if about != "" {
		words.Add(secondary(about))
	}
	return controlRow(padded(0, 0, 8, 0, besideFirst(mark, first, words)), trailing...)
}
