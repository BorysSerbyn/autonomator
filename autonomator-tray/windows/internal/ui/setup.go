package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Setup struct {
	followsWhileShown
	cli    cli.CLI
	win    fyne.Window
	follow Follow
	async  Async
	open   func(contract.RunStatusTarget)

	problems   []contract.SetupStep
	settings   []contract.SettingState
	loaded     bool
	loadError  string
	errors     map[string]string
	working    map[string]bool
	granter    *granter
	generation int

	scroll *container.Scroll
}

func NewSetup(c cli.CLI, win fyne.Window, follow Follow, async Async, open func(contract.RunStatusTarget)) *Setup {
	s := &Setup{cli: c, win: win, follow: follow, async: async, open: open, errors: map[string]string{}, working: map[string]bool{}}
	s.granter = newGranter(c, async, s.refresh, func() {})
	s.scroll = container.NewVScroll(container.NewVBox())
	return s
}

func (s *Setup) Content() fyne.CanvasObject { return s.scroll }

func (s *Setup) Load() {
	s.whileShown(func(ctx context.Context) { s.follow(ctx, s.followed, "setup", "--watch") })
}

func (s *Setup) followed(line []byte) { s.show(cli.Parse[contract.SetupOutput](line)) }

func (s *Setup) checkAgain() {
	s.async(func() func() {
		out, err := s.cli.Setup(cli.SetupFlags{})
		return func() { s.show(out, err) }
	})
}

func (s *Setup) show(out contract.SetupOutput, err error) {
	s.loaded, s.loadError = true, errText(err)
	if err == nil {
		s.forgetGone(out.Problems)
		s.problems = out.Problems
	}
	s.refresh()
	s.loadSettings()
}

func (s *Setup) forgetGone(left []contract.SetupStep) {
	for _, p := range s.problems {
		if id := workOf(p); !slices.ContainsFunc(left, func(l contract.SetupStep) bool { return workOf(l) == id }) {
			delete(s.errors, id)
			if permission := allowed(p); permission != "" {
				s.granter.forget(permission)
			}
		}
	}
}

func (s *Setup) loadSettings() {
	if !slices.ContainsFunc(s.problems, setsASetting) {
		return
	}
	s.generation++
	mine := s.generation
	s.async(func() func() {
		settings, err := s.cli.SettingsList(cli.SettingsListFlags{Scope: "providers"})
		return func() {
			if mine != s.generation {
				return
			}
			s.settings, s.loadError = settings, errText(err)
			s.refresh()
		}
	})
}

func setsASetting(p contract.SetupStep) bool {
	return slices.ContainsFunc(p.Actions, func(a contract.Action) bool { return a.Setting != "" })
}

func (s *Setup) run(id string, work func() error) {
	s.working[id] = true
	s.refresh()
	s.async(func() func() {
		err := work()
		return func() {
			delete(s.working, id)
			if err != nil {
				s.errors[id] = err.Error()
			} else {
				delete(s.errors, id)
			}
			s.refresh()
			s.loadSettings()
		}
	})
}

func (s *Setup) setting(id, key, value string, reset bool) {
	s.run(id, func() error {
		var err error
		if reset {
			_, err = s.cli.SettingsReset(key)
		} else {
			_, err = s.cli.SettingsSet(key, value)
		}
		return err
	})
}

func (s *Setup) refresh() {
	setContent(s.scroll, padded(16, 16, 16, 16, s.render()))
}

func (s *Setup) render() fyne.CanvasObject {
	box := container.NewVBox(s.header())
	if s.loadError != "" {
		box.Add(banner("Couldn't read setup", s.loadError))
	}
	var rows []fyne.CanvasObject
	for _, p := range s.problems {
		rows = append(rows, s.problemView(p))
	}
	if len(rows) > 0 {
		box.Add(dividedCard(rows))
	}
	return box
}

func (s *Setup) header() fyne.CanvasObject {
	done := s.loaded && s.loadError == "" && len(s.problems) == 0
	icon := widget.NewIcon(primaryIcon("list"))
	if done {
		icon = widget.NewIcon(successIcon("check"))
	}
	titles := lines(pageTitle("Setup"))
	switch {
	case done:
		titles.Add(secondary("Everything is set up."))
	case len(s.problems) == 1:
		titles.Add(secondary("1 thing to set up."))
	default:
		titles.Add(secondary(fmt.Sprintf("%d things to set up.", len(s.problems))))
	}
	again := widget.NewButtonWithIcon("Check Again", refreshIcon(), s.checkAgain)
	return container.NewBorder(nil, nil, container.NewCenter(padded(0, 0, 2, 4, sized(30, icon))), container.NewCenter(again), titles)
}

func (s *Setup) problemView(p contract.SetupStep) fyne.CanvasObject {
	id := workOf(p)
	words := lines(newCopyArea(heading(p.Title, false), copyItem{"Copy Problem", p.Text}))
	if p.Detail != "" {
		words.Add(secondary(p.Detail))
	}
	var controls []fyne.CanvasObject
	if p.Button != nil {
		button := widget.NewButton(p.Button.Label, func() { s.take(p) })
		if p.Button.Name == "allow" {
			enableIf(button, s.granter.granting == "")
			if note := s.granter.notes[allowed(p)]; note != "" {
				words.Add(secondary(note))
			}
		}
		if s.working[id] {
			button.Disable()
		}
		controls = append(controls, button)
	}
	if s.working[id] {
		controls = append([]fyne.CanvasObject{spinner()}, controls...)
	}
	if err := cmp.Or(s.errors[id], s.granter.errors[allowed(p)]); err != "" {
		words.Add(errorRow(err))
	}
	row := container.New(&stackLayout{}, padded(0, 0, 0, 8, controlRow(words, controls...)))
	for _, a := range p.Actions {
		for _, st := range s.settings {
			if key := st.Key; key == a.Setting {
				row.Add(padded(0, 8, 10, 10, card(true, settingRow(s.win, asListed(st, key), "", s.working[id],
					func(v string) { s.setting(id, key, v, false) }, func() { s.setting(id, key, "", true) }))))
			}
		}
	}
	return row
}

func allowed(p contract.SetupStep) string {
	if p.Button == nil || p.Button.Name != "allow" {
		return ""
	}
	return p.Button.Command[len(p.Button.Command)-1]
}

func workOf(p contract.SetupStep) string {
	if p.Button != nil {
		return workOfAction(*p.Button)
	}
	return p.Text
}

func workOfAction(a contract.Action) string { return strings.Join(a.Command, " ") }

func (s *Setup) take(p contract.SetupStep) {
	runs := func(a contract.Action) { s.run(workOfAction(a), func() error { return s.cli.Take(nil, a) }) }
	switch {
	case p.Button.Review:
		s.open(p.RunStatusTarget)
	case p.Button.Name == "add":
		addsAProvider(s.cli, s.win, s.async, func(_ string, in contract.Action) { runs(in) })
	case p.Button.Name == "allow":
		s.granter.grant(allowed(p))
	default:
		runs(*p.Button)
	}
}
