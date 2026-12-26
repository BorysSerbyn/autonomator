package ui

import (
	"fmt"
	"reflect"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Setup struct {
	cli   cli.CLI
	win   fyne.Window
	async Async
	open  func(contract.RunStatusTarget)

	problems   []contract.SetupProblem
	settings   []contract.SettingState
	loaded     bool
	loadError  string
	errors     map[string]string
	working    map[string]bool
	granter    *granter
	generation int

	scroll *container.Scroll
}

func NewSetup(c cli.CLI, win fyne.Window, async Async, open func(contract.RunStatusTarget)) *Setup {
	s := &Setup{cli: c, win: win, async: async, open: open, errors: map[string]string{}, working: map[string]bool{}}
	s.granter = newGranter(c, async, func() { s.refresh() }, func() { s.Load() })
	s.scroll = container.NewVScroll(container.NewVBox())
	return s
}

func (s *Setup) Content() fyne.CanvasObject { return s.scroll }

func (s *Setup) Load() {
	s.generation++
	mine := s.generation
	s.async(func() func() {
		out, err := s.cli.Setup(cli.SetupFlags{})
		var settings []contract.SettingState
		if err == nil && slices.ContainsFunc(out.Problems, setsASetting) {
			settings, err = s.cli.SettingsList(cli.SettingsListFlags{Scope: "app"})
		}
		return func() {
			if mine != s.generation {
				return
			}
			was := s.loadError
			changed := !s.loaded || !reflect.DeepEqual(out.Problems, s.problems) || !reflect.DeepEqual(settings, s.settings)
			if err != nil {
				s.loadError = err.Error()
			} else {
				s.problems, s.settings, s.loadError = out.Problems, settings, ""
			}
			s.loaded = true
			if changed || was != s.loadError {
				s.refresh()
			}
		}
	})
}

func setsASetting(p contract.SetupProblem) bool {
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
			s.Load()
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
	for _, p := range s.problems {
		box.Add(card(false, s.problemView(p)))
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
	again := widget.NewButtonWithIcon("Check Again", refreshIcon(), s.Load)
	return container.NewBorder(nil, nil, container.NewCenter(padded(0, 0, 2, 4, sized(30, icon))), container.NewCenter(again), titles)
}

func (s *Setup) problemView(p contract.SetupProblem) fyne.CanvasObject {
	id := p.Text
	busy := s.working[id]
	words := lines(newCopyArea(heading(p.Text, false), copyItem{"Copy Problem", p.Text}))
	if p.Fix != "" {
		words.Add(secondary(p.Fix))
	}
	fixes, buttons := container.NewVBox(), container.NewHBox()
	for _, a := range p.Actions {
		switch {
		case a.Setting != "":
			for _, st := range s.settings {
				if st.Key == a.Setting {
					key := st.Key
					fixes.Add(card(true, settingRow(s.win, st, key, "", busy,
						func(v string) { s.setting(id, key, v, false) }, func() { s.setting(id, key, "", true) })))
				}
			}
		case a.Review:
			buttons.Add(widget.NewButton(a.Label, func() { s.open(p.RunStatusTarget) }))
		case a.Name == "allow":
			permission := a.Command[len(a.Command)-1]
			b := widget.NewButton(a.Label, func() { s.granter.grant(permission) })
			if s.granter.granting != "" {
				b.Disable()
			}
			buttons.Add(b)
			if note := s.granter.notes[permission]; note != "" {
				words.Add(secondary(note))
			}
		default:
			b := widget.NewButton(a.Label, func() { s.run(id, func() error { return s.cli.Take(nil, a) }) })
			if busy {
				b.Disable()
			}
			buttons.Add(b)
		}
	}
	if busy {
		buttons.Add(spinner())
	}
	if len(buttons.Objects) > 0 {
		fixes.Add(buttons)
	}
	if err := s.errors[id]; err != "" {
		fixes.Add(errorRow(err))
	}
	inset := theme.InnerPadding()
	return container.NewVBox(words, padded(0, inset, inset, inset, fixes))
}
