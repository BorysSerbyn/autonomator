package ui

import (
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const UsageEvery = 15 * time.Minute

type Settings struct {
	cli          cli.CLI
	win          fyne.Window
	async, aside Async
	appName      string
	now          func() time.Time

	settings                    []contract.SettingState
	errors                      map[string]string
	loadError                   string
	loginItems                  *contract.LoginItemsOutput
	loginError                  string
	usage                       *contract.UsageReport
	usageError                  string
	remotes                     *remotes
	status                      *contract.RunStatus
	expanded                    map[string]bool
	openedDefaults              bool
	generation, usageGeneration int

	scroll *container.Scroll
}

func NewSettings(c cli.CLI, win fyne.Window, async, aside Async, appName string) *Settings {
	s := &Settings{cli: c, win: win, async: async, aside: aside, appName: appName, now: time.Now,
		errors: map[string]string{}, expanded: map[string]bool{}}
	s.remotes = newRemotes(c, win, async, s.refresh)
	s.scroll = container.NewVScroll(container.NewVBox())
	return s
}

func (s *Settings) Update(st *contract.RunStatus) {
	changed := s.status != nil && shownChanged(s.status, st, s.now())
	s.status = st
	if changed {
		s.remotes.load()
	}
}

func (s *Settings) Content() fyne.CanvasObject { return s.scroll }

func (s *Settings) Load() {
	s.generation++
	mine := s.generation
	s.async(func() func() {
		type answer struct {
			list  []contract.SettingState
			err   error
			items contract.LoginItemsOutput
			iErr  error
		}
		var a answer
		done := make(chan struct{})
		go func() {
			a.items, a.iErr = s.cli.LoginItemsStatus()
			close(done)
		}()
		a.list, a.err = s.cli.SettingsList(cli.SettingsListFlags{Scope: "app"})
		<-done
		return func() {
			if mine != s.generation {
				return
			}
			if a.err != nil {
				s.loadError = "Couldn't read the settings: " + a.err.Error()
			} else {
				s.settings, s.loadError = a.list, ""
				s.openDefaults()
			}
			s.loginItems = nil
			if a.iErr == nil {
				s.loginItems = &a.items
			}
			s.refresh()
		}
	})
	s.LoadUsage()
	s.remotes.load()
}

func (s *Settings) LoadUsage() {
	s.usageGeneration++
	mine := s.usageGeneration
	s.aside(func() func() {
		r, err := s.cli.Usage()
		return func() {
			if mine != s.usageGeneration {
				return
			}
			if err != nil {
				s.usageError = err.Error()
			} else {
				s.usage, s.usageError = &r, ""
			}
			s.refresh()
		}
	})
}

func (s *Settings) openDefaults() {
	if s.openedDefaults || len(s.settings) == 0 {
		return
	}
	s.openedDefaults = true
	if len(s.expanded) == 0 {
		for _, g := range keyTree(s.settings) {
			s.expanded[g.id] = true
		}
	}
}

func (s *Settings) toggle(id string) {
	s.expanded[id] = !s.expanded[id]
	s.refresh()
}

func (s *Settings) set(key, value string) {
	s.apply(key, func() error {
		_, err := s.cli.SettingsSet(key, value)
		return err
	})
}

func (s *Settings) reset(key string) {
	s.apply(key, func() error {
		_, err := s.cli.SettingsReset(key)
		return err
	})
}

func (s *Settings) apply(key string, change func() error) {
	s.async(func() func() {
		err := change()
		return func() {
			if err != nil {
				s.errors[key] = err.Error()
			} else {
				delete(s.errors, key)
			}
			s.Load()
		}
	})
}

func (s *Settings) setStartAtLogin(on bool) {
	s.async(func() func() {
		loginItems := s.cli.LoginItemsDisable
		if on {
			loginItems = s.cli.LoginItemsEnable
		}
		items, err := loginItems()
		return func() {
			if err != nil {
				s.loginError = err.Error()
			} else {
				s.loginItems, s.loginError = &items, ""
			}
			s.refresh()
		}
	})
}

func (s *Settings) refresh() {
	setContent(s.scroll, padded(16, 16, 16, 16, s.render()))
}

func (s *Settings) render() fyne.CanvasObject {
	if s.loadError != "" {
		return container.NewVBox(banner("No settings", s.loadError))
	}
	box := container.NewVBox(card(false, s.startAtLogin()), card(false, usageView(s.usage, s.usageError)...),
		s.remotes.view())
	for _, g := range keyTree(s.settings) {
		box.Add(s.groupView(g))
	}
	return box
}

func (s *Settings) startAtLogin() fyne.CanvasObject {
	installed := s.loginItems != nil && s.loginItems.Installed
	about := "Available once the app is installed."
	if installed {
		about = s.appName + " starts when you log in."
	}
	left := lines(widget.NewLabel("Start at login"), secondary(about))
	if s.loginError != "" {
		left.Add(errorRow(s.loginError))
	}
	toggle := widget.NewCheck("", nil)
	toggle.Checked = s.loginItems != nil && s.loginItems.Enabled
	toggle.OnChanged = s.setStartAtLogin
	if !installed {
		toggle.Disable()
	}
	return padded(6, 6, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, container.NewCenter(toggle), left))
}

func (s *Settings) groupView(g *group) fyne.CanvasObject {
	objects := []fyne.CanvasObject{s.groupHeader(g, true)}
	if s.expanded[g.id] {
		objects = append(objects, s.rows(g.entries)...)
		for _, sub := range g.groups {
			inner := []fyne.CanvasObject{s.groupHeader(sub, false)}
			if s.expanded[sub.id] {
				inner = append(inner, s.rows(sub.entries)...)
			}
			objects = append(objects, padded(2, 10, 10, 10, card(true, inner...)))
		}
	}
	return card(false, objects...)
}

func (s *Settings) groupHeader(g *group, prominent bool) fyne.CanvasObject {
	n := g.count()
	count := widget.NewLabel(fmt.Sprintf("%d settings", n))
	if n == 1 {
		count.SetText("1 setting")
	}
	count.Importance = widget.LowImportance
	return newDisclosure(s.expanded[g.id], prominent, func() { s.toggle(g.id) },
		container.NewBorder(nil, nil, nil, count, heading(g.name, prominent)))
}

func (s *Settings) rows(entries []entry) []fyne.CanvasObject {
	var objects []fyne.CanvasObject
	for _, e := range entries {
		key := e.setting.Key
		objects = append(objects, divider(), settingRow(s.win, e.setting, e.label, s.errors[key], false,
			func(v string) { s.set(key, v) }, func() { s.reset(key) }))
	}
	return objects
}
