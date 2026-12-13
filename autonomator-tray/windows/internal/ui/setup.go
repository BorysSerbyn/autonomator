package ui

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Setup struct {
	cli         cli.CLI
	win         fyne.Window
	async       Async
	openRoutine func(section, routine string)

	steps     []contract.SetupStep
	groups    []contract.SetupGroup
	done      bool
	remaining int
	loaded    bool
	loadError string
	errors    map[string]string
	working   map[string]bool
	toggled   map[string]bool

	templates       []contract.TemplateInfo
	templatesLoaded bool
	chosen          map[string]bool
	projects        map[string]bool
	prepared        map[string]bool
	values          map[string]map[string]string
	backend         *contract.SettingState
	backendSettings []contract.SettingState
	turnOns         map[string]*turnOn
	granter         *granter
	autoStarted     map[string]bool
	generation      int

	scroll *container.Scroll
}

func NewSetup(c cli.CLI, win fyne.Window, async Async, openRoutine func(section, routine string)) *Setup {
	s := &Setup{
		cli: c, win: win, async: async, openRoutine: openRoutine,
		errors: map[string]string{}, working: map[string]bool{}, toggled: map[string]bool{},
		chosen: map[string]bool{}, projects: map[string]bool{}, prepared: map[string]bool{},
		values: map[string]map[string]string{}, turnOns: map[string]*turnOn{}, autoStarted: map[string]bool{},
	}
	s.granter = newGranter(c, async, func() { s.refresh() }, func() { s.Load() })
	s.scroll = container.NewVScroll(container.NewVBox())
	s.refresh()
	return s
}

func (s *Setup) Content() fyne.CanvasObject { return s.scroll }

func stepID(step contract.SetupStep) string { return step.Step + ":" + step.Subject }

func (s *Setup) isOpen(step contract.SetupStep) bool {
	if open, ok := s.toggled[stepID(step)]; ok {
		return open
	}
	return !step.Done && !step.Optional
}

func (s *Setup) toggle(step contract.SetupStep) {
	open := !s.isOpen(step)
	s.toggled[stepID(step)] = open
	if open {
		s.prepare(step)
	}
	s.refresh()
}

func (s *Setup) Load() {
	s.generation++
	mine := s.generation
	s.async(func() func() {
		out, err := s.cli.Setup()
		return func() {
			if mine != s.generation {
				return
			}
			was := s.loadError
			changed := !s.loaded || !reflect.DeepEqual(out, contract.SetupOutput{Steps: s.steps, Groups: s.groups, Done: s.done, Remaining: s.remaining})
			if err != nil {
				s.loadError = err.Error()
			} else {
				s.steps, s.groups, s.done, s.remaining, s.loadError = out.Steps, out.Groups, out.Done, out.Remaining, ""
				for _, step := range out.Steps {
					if s.isOpen(step) {
						s.prepare(step)
					}
				}
				for _, step := range out.Steps {
					if step.Auto && !step.Done && len(step.Actions) > 0 && !step.Actions[0].Review && !s.autoStarted[stepID(step)] {
						s.autoStarted[stepID(step)] = true
						s.take(step, step.Actions[0])
					}
				}
			}
			s.loaded = true
			if changed || err != nil || was != s.loadError {
				s.refresh()
			}
		}
	})
}

func (s *Setup) prepare(step contract.SetupStep) {
	switch step.Step {
	case "templates":
		if !s.templatesLoaded {
			s.loadTemplates(step)
		}
	case "backend":
		s.loadBackend(step)
	}
}

func (s *Setup) take(step contract.SetupStep, a contract.Action) {
	s.run(step, func() error { return s.cli.Take(nil, a) }, nil)
}

func (s *Setup) run(step contract.SetupStep, work func() error, then func()) {
	id := stepID(step)
	s.working[id] = true
	s.refresh()
	s.async(func() func() {
		err := work()
		return func() {
			delete(s.working, id)
			s.setError(id, err)
			if then != nil {
				then()
			}
			s.refresh()
			s.Load()
		}
	})
}

func (s *Setup) setError(id string, err error) {
	if err != nil {
		s.errors[id] = err.Error()
	} else {
		delete(s.errors, id)
	}
}

func (s *Setup) loadTemplates(step contract.SetupStep) {
	s.async(func() func() {
		list, err := s.cli.Templates()
		return func() {
			if err != nil {
				s.errors[stepID(step)] = err.Error()
			} else {
				s.templates, s.templatesLoaded = list, true
			}
			s.refresh()
		}
	})
}

func (s *Setup) allProjects() []string {
	var seen []string
	for _, t := range s.templates {
		if t.Project != "" && !slices.Contains(seen, t.Project) {
			seen = append(seen, t.Project)
		}
	}
	return seen
}

func (s *Setup) offered() []contract.TemplateInfo {
	var out []contract.TemplateInfo
	for _, t := range s.templates {
		if t.Project == "" || s.projects[t.Project] {
			out = append(out, t)
		}
	}
	return out
}

func (s *Setup) install(step contract.SetupStep) {
	type pick struct {
		id     string
		values []cli.Value
	}
	var picked []pick
	for _, t := range s.offered() {
		if !s.chosen[t.ID] {
			continue
		}
		p := pick{id: t.ID}
		for name, v := range s.values[t.ID] {
			if v != "" {
				p.values = append(p.values, cli.Value{Name: name, Value: v})
			}
		}
		slices.SortFunc(p.values, func(a, b cli.Value) int { return strings.Compare(a.Name, b.Name) })
		picked = append(picked, p)
	}
	s.run(step, func() error {
		var failures []string
		for _, p := range picked {
			if err := s.cli.InstallTemplate(p.id, p.values); err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", p.id, err))
			}
		}
		if len(failures) > 0 {
			return errors.New(strings.Join(failures, "\n"))
		}
		return nil
	}, func() {
		s.chosen = map[string]bool{}
		s.loadTemplates(step)
	})
}

func (s *Setup) loadBackend(step contract.SetupStep) {
	s.async(func() func() {
		list, err := s.cli.AppSettings()
		return func() {
			if err != nil {
				s.errors[stepID(step)] = err.Error()
				s.refresh()
				return
			}
			var backend *contract.SettingState
			var settings []contract.SettingState
			for i := range list {
				if list[i].Key == step.Setting {
					backend = &list[i]
				}
			}
			for _, key := range step.Settings {
				for _, setting := range list {
					if setting.Key == key {
						settings = append(settings, setting)
					}
				}
			}
			if backend == nil {
				s.errors[stepID(step)] = "The core lists no setting for this step."
			} else if reflect.DeepEqual(backend, s.backend) && reflect.DeepEqual(settings, s.backendSettings) {
				return
			}
			s.backend, s.backendSettings = backend, settings
			s.refresh()
		}
	})
}

func (s *Setup) setBackend(step contract.SetupStep, value string) {
	if s.backend == nil {
		return
	}
	key := s.backend.Key
	s.backend.ValueText = value
	s.run(step, func() error {
		_, err := s.cli.SetSetting(key, value)
		return err
	}, nil)
}

func (s *Setup) setBackendSetting(step contract.SetupStep, key, value string, reset bool) {
	for i := range s.backendSettings {
		if s.backendSettings[i].Key == key && !reset {
			s.backendSettings[i].ValueText = value
		}
	}
	s.run(step, func() error {
		var err error
		if reset {
			_, err = s.cli.ResetSetting(key)
		} else {
			_, err = s.cli.SetSetting(key, value)
		}
		return err
	}, nil)
}

func (s *Setup) stepActions(id string) func() []contract.Action {
	return func() []contract.Action {
		for _, st := range s.steps {
			if stepID(st) == id {
				return st.Actions
			}
		}
		return nil
	}
}

func (s *Setup) turnOnFor(step contract.SetupStep) *turnOn {
	id := stepID(step)
	if t, ok := s.turnOns[id]; ok {
		return t
	}
	var seen *contract.HookView
	standing := func() (bool, []contract.DependencyRow) {
		if seen == nil {
			return false, nil
		}
		return seen.Trusted, seen.Dependencies
	}
	review := func() (reviewed, error) {
		v, err := s.cli.Routine(step.Section, step.Subject)
		if err != nil {
			return reviewed{}, err
		}
		seen = &v
		return reviewOf(s.cli, func() []contract.Action { return v.Actions }, routineReviewed)()
	}
	t := newTurnOn(s.cli, s.async, s.win, step.Subject, newPendingAction(s.async, s.refresh), s.stepActions(id), standing, review, s.Load)
	s.turnOns[id] = t
	return t
}

func (s *Setup) trustFor(step contract.SetupStep) *turnOn {
	id := "trust:" + stepID(step)
	if t, ok := s.turnOns[id]; ok {
		return t
	}
	actions := s.stepActions(stepID(step))
	standing := func() (bool, []contract.DependencyRow) { return false, nil }
	t := newTurnOn(s.cli, s.async, s.win, step.Subject, newPendingAction(s.async, s.refresh), actions, standing,
		reviewOf(s.cli, actions, appReviewed), s.Load)
	t.verb = "trust"
	s.turnOns[id] = t
	return t
}

func (s *Setup) buttons(step contract.SetupStep) []fyne.CanvasObject {
	if step.Done {
		return nil
	}
	var out []fyne.CanvasObject
	for _, a := range step.Actions {
		switch a.Name {
		case "turn-on":
			if b := s.turnOnFor(step).button(); b != nil {
				out = append(out, b)
			}
		case "review":
		case "trust":
			if !a.Review {
				out = append(out, s.button(a.Label, step, func() { s.take(step, a) }))
			} else if b := s.trustFor(step).button(); b != nil {
				out = append(out, b)
			}
		case "allow":
			b := widget.NewButton(a.Label, func() { s.granter.grant(step.Subject) })
			if s.granter.granting != "" {
				b.Disable()
			}
			out = append(out, b)
		default:
			out = append(out, s.button(a.Label, step, func() { s.take(step, a) }))
		}
	}
	if step.Step == "routine" && step.Subject != "" {
		section, routine := step.Section, step.Subject
		out = append(out, widget.NewButton("Open "+routine+"…", func() { s.openRoutine(section, routine) }))
	}
	return out
}

func (s *Setup) refresh() {
	setContent(s.scroll, padded(16, 16, 16, 16, s.render()))
}

func (s *Setup) render() fyne.CanvasObject {
	box := container.NewVBox(s.header())
	if s.loadError != "" {
		box.Add(banner("Couldn't read setup", s.loadError))
	}
	for _, g := range s.groups {
		var steps []contract.SetupStep
		for _, step := range s.steps {
			if step.Group == g.Title {
				steps = append(steps, step)
			}
		}
		switch {
		case len(steps) == 0:
		case len(steps) == 1 && g.Single:
			box.Add(card(false, s.stepView(steps[0], true)))
		default:
			box.Add(card(false, s.groupView(g, steps)...))
		}
	}
	return box
}

func (s *Setup) header() fyne.CanvasObject {
	icon := widget.NewIcon(primaryIcon("list"))
	if s.done {
		icon = widget.NewIcon(successIcon("check"))
	}
	titles := lines(pageTitle("Setup"))
	if s.loaded {
		subtitle := "Everything is set up."
		switch {
		case s.done:
		case s.remaining == 1:
			subtitle = "1 step to go."
		default:
			subtitle = fmt.Sprintf("%d steps to go.", s.remaining)
		}
		titles.Add(secondary(subtitle))
	}
	again := widget.NewButtonWithIcon("Check Again", refreshIcon(), s.Load)
	return container.NewBorder(nil, nil, container.NewCenter(padded(0, 0, 2, 4, sized(30, icon))), container.NewCenter(again), titles)
}

func (s *Setup) groupView(g contract.SetupGroup, steps []contract.SetupStep) []fyne.CanvasObject {
	id := "group:" + g.Title
	allDone := !slices.ContainsFunc(steps, func(st contract.SetupStep) bool { return !st.Done })
	open, ok := s.toggled[id]
	if !ok {
		open = !allDone
	}
	progress := widget.NewLabel(g.Progress)
	if allDone {
		progress.Importance = widget.LowImportance
	}
	trailing := container.NewHBox(progress)
	if allDone {
		trailing.Objects = append([]fyne.CanvasObject{container.NewCenter(sized(18, doneMark()))}, trailing.Objects...)
	}
	objects := []fyne.CanvasObject{newDisclosure(open, true, func() {
		s.toggled[id] = !open
		s.refresh()
	}, container.NewBorder(nil, nil, nil, trailing, heading(g.Title, true)))}
	if !open {
		return objects
	}
	for _, step := range steps {
		objects = append(objects, divider(), s.stepRow(step))
	}
	return objects
}

func (s *Setup) stepView(step contract.SetupStep, prominent bool) fyne.CanvasObject {
	open := s.isOpen(step)
	row := newDisclosure(open, prominent, func() { s.toggle(step) },
		container.NewBorder(nil, nil, container.NewCenter(mark(step)), container.NewCenter(s.stepTags(step)), stepText(step, prominent, open)))
	row.copies = []copyItem{{"Copy Status", step.Status}}
	if !open {
		return row
	}
	body := container.NewVBox()
	if step.Ask != "" && !step.Done {
		body.Add(text(step.Ask))
	}
	if p := s.picker(step); p != nil {
		body.Add(p)
	}
	if buttons := s.buttons(step); len(buttons) > 0 {
		body.Add(container.NewHBox(buttons...))
	}
	for _, msg := range s.notes(step) {
		body.Add(errorRow(msg))
	}
	return container.NewVBox(row, padded(0, 14, 60, rowInset, body))
}

func (s *Setup) picker(step contract.SetupStep) fyne.CanvasObject {
	switch step.Step {
	case "templates":
		return s.templatePicker(step)
	case "backend":
		return s.backendPicker(step)
	}
	return nil
}

func (s *Setup) button(label string, step contract.SetupStep, tapped func()) fyne.CanvasObject {
	b := widget.NewButton(label, tapped)
	if s.working[stepID(step)] {
		b.Disable()
	}
	return container.NewHBox(b)
}

func (s *Setup) stepRow(step contract.SetupStep) fyne.CanvasObject {
	prepare := ""
	if !step.Done {
		prepare = step.Prepare
	}
	trailing := container.NewHBox()
	if prepare == "" {
		for _, b := range s.buttons(step) {
			trailing.Add(container.NewCenter(b))
		}
	}
	trailing.Add(container.NewCenter(s.stepTags(step)))
	head := container.NewBorder(nil, nil, container.NewCenter(mark(step)), trailing, stepText(step, false, true))
	box := container.NewVBox(newCopyArea(head, copyItem{"Copy Status", step.Status}))
	if p := s.picker(step); p != nil && !step.Done {
		box.Add(padded(4, 0, 28, 0, p))
	}
	if prepare != "" {
		box.Add(padded(4, 0, 28, 0, s.preparation(step, prepare)))
	}
	for _, msg := range s.notes(step) {
		box.Add(padded(0, 0, 28, 0, errorRow(msg)))
	}
	return padded(4, 4, rowInset+20, rowInset, box)
}

func (s *Setup) notes(step contract.SetupStep) []string {
	out := []string{s.errors[stepID(step)]}
	if cli.Can(step.Actions, "allow") {
		out = append(out, s.granter.notes[step.Subject], s.granter.errors[step.Subject])
	}
	return slices.DeleteFunc(out, func(m string) bool { return m == "" })
}

func stepText(step contract.SetupStep, prominent, expanded bool) fyne.CanvasObject {
	status := secondary(step.Status)
	if !expanded {
		status.Wrapping, status.Truncation = fyne.TextWrapOff, fyne.TextTruncateEllipsis
	}
	return lines(heading(step.Title, prominent), status)
}

func (s *Setup) stepTags(step contract.SetupStep) fyne.CanvasObject {
	switch {
	case s.working[stepID(step)]:
		return spinner()
	case step.Done:
		return tag("Done", successColour)
	case step.Optional:
		return tag("Optional", "")
	}
	return container.NewHBox()
}

func (s *Setup) signInButton(step contract.SetupStep, enabled bool) fyne.CanvasObject {
	busy := s.working[stepID(step)]
	a, _ := cli.Find(step.Actions, "sign-in")
	b := widget.NewButton(a.Label, func() { s.take(step, a) })
	if busy || !enabled {
		b.Disable()
	}
	box := container.NewHBox()
	if busy {
		box.Add(container.NewCenter(secondaryLine("Finish in your browser.")))
	}
	box.Add(b)
	return box
}

func (s *Setup) templatePicker(step contract.SetupStep) fyne.CanvasObject {
	if !s.templatesLoaded {
		if s.errors[stepID(step)] == "" {
			return spinner()
		}
		return nil
	}
	box := container.NewVBox()
	if projects := s.allProjects(); len(projects) > 0 {
		box.Add(s.projectPicker(projects))
	}
	if offered := s.offered(); len(offered) > 0 {
		var rows []fyne.CanvasObject
		for i, t := range offered {
			if i > 0 {
				rows = append(rows, padded(0, 0, 42, 0, widget.NewSeparator()))
			}
			rows = append(rows, s.templateRow(t))
		}
		box.Add(card(true, rows...))
	}
	if len(s.templates) == 0 {
		box.Add(secondary("No templates to install."))
		return box
	}
	install := widget.NewButton("Install Selected", func() { s.install(step) })
	install.Importance = widget.HighImportance
	picked := false
	for _, t := range s.offered() {
		picked = picked || s.chosen[t.ID]
	}
	if !picked || s.working[stepID(step)] {
		install.Disable()
	}
	box.Add(right(install))
	return box
}

func (s *Setup) projectPicker(projects []string) fyne.CanvasObject {
	var chips []fyne.CanvasObject
	for _, p := range projects {
		on := s.projects[p]
		icon := addIcon()
		if on {
			icon = checkIcon()
		}
		b := widget.NewButtonWithIcon(p, icon, func() {
			if on {
				delete(s.projects, p)
			} else {
				s.projects[p] = true
			}
			s.refresh()
		})
		if on {
			b.Importance = widget.HighImportance
		}
		chips = append(chips, b)
	}
	note := "Templates for any project are below; pick your projects to see theirs too."
	if len(s.projects) > 0 {
		note = "Showing templates for any project and for the projects picked."
	}
	return container.NewVBox(newFlow(chips...), secondary(note))
}

func (s *Setup) templateRow(t contract.TemplateInfo) fyne.CanvasObject {
	check := widget.NewCheck("", nil)
	check.Checked = s.chosen[t.ID]
	check.OnChanged = func(on bool) {
		if on {
			s.chosen[t.ID] = true
		} else {
			delete(s.chosen, t.ID)
		}
		s.refresh()
	}
	if t.Installed {
		check.Disable()
	}
	id := widget.NewLabel(t.ID)
	id.TextStyle = fyne.TextStyle{Monospace: true}
	id.SizeName = captionSize
	id.Importance = widget.LowImportance
	name := heading(t.Name, false)
	name.Wrapping = fyne.TextWrapOff
	title := container.NewHBox(name, padded(theme.TextSize()-theme.CaptionTextSize(), 0, -theme.InnerPadding(), 0, id))
	if t.Installed {
		title.Add(tag("Installed", ""))
	}
	about := lines(title)
	if t.Description != "" {
		about.Add(secondary(t.Description))
	}
	for _, w := range t.With {
		if !w.Installed && w.RunsHere {
			about.Add(secondary("Comes with the " + w.Kind + " " + w.Name + " (" + w.ID + "), installed with it"))
		}
	}
	box := container.NewVBox(container.NewBorder(nil, nil, container.NewVBox(padded(1, 0, 0, -theme.InnerPadding(), check)), nil, about))
	if s.chosen[t.ID] && len(t.Params) > 0 {
		params := container.NewVBox()
		for _, p := range t.Params {
			params.Add(s.paramField(t.ID, p))
		}
		box.Add(padded(0, 0, 36, 0, params))
	}
	return padded(4, 4, 6, rowInset-8, box)
}

func (s *Setup) paramField(template string, p contract.Parameter) fyne.CanvasObject {
	placeholder := p.DefaultText
	if placeholder == "" && p.Required {
		placeholder = "Required"
	}
	value := s.values[template][p.Name]
	keep := func(v string) {
		if s.values[template] == nil {
			s.values[template] = map[string]string{}
		}
		s.values[template][p.Name] = v
	}
	name := widget.NewLabel(p.Name)
	label := container.NewHBox(name)
	if p.Required {
		star := widget.NewLabel("*")
		star.Importance = widget.DangerImportance
		star.TextStyle = fyne.TextStyle{Bold: true}
		label.Add(star)
	}
	var field fyne.CanvasObject
	if len(p.Enum) > 0 {
		first := "Default"
		if placeholder != "" {
			first = "Default (" + placeholder + ")"
		}
		selected := first
		if value != "" {
			selected = value
		}
		_, field = picker(append([]string{first}, p.Enum...), selected, func(v string) {
			if v == first {
				v = ""
			}
			keep(v)
		})
	} else {
		e := widget.NewEntry()
		e.SetText(value)
		e.PlaceHolder = placeholder
		e.OnChanged = keep
		field = fixedWidth(260, e)
	}
	box := container.NewVBox(container.NewBorder(nil, nil, fixedWidth(120, label), nil, container.NewHBox(field)))
	if p.Description != "" {
		box.Add(padded(0, 0, 124, 0, secondary(p.Description)))
	}
	return box
}

func (s *Setup) backendPicker(step contract.SetupStep) fyne.CanvasObject {
	if s.backend == nil {
		if s.errors[stepID(step)] == "" {
			return spinner()
		}
		return nil
	}
	busy := s.working[stepID(step)]
	choices := widget.NewRadioGroup(s.backend.Enum, nil)
	choices.Required = true
	choices.Selected = s.backend.ValueText
	choices.OnChanged = func(v string) {
		if v != "" && v != s.backend.ValueText {
			s.setBackend(step, v)
		}
	}
	if busy {
		choices.Disable()
	}
	box := container.NewVBox(choices)
	for _, setting := range s.backendSettings {
		key := setting.Key
		box.Add(card(true, settingRow(s.win, setting, key, "", busy,
			func(v string) { s.setBackendSetting(step, key, v, false) },
			func() { s.setBackendSetting(step, key, "", true) })))
	}
	return box
}

func (s *Setup) preparation(step contract.SetupStep, prepare string) fyne.CanvasObject {
	id := stepID(step)
	subject := step.Subject
	if subject == "" {
		subject = "this"
	}
	steps := container.New(&linesLayout{gap: 6})
	for _, l := range numbered(prepare) {
		number := widget.NewLabel(l.number)
		number.Importance = widget.LowImportance
		number.TextStyle = fyne.TextStyle{Bold: true}
		number.Alignment = fyne.TextAlignTrailing
		steps.Add(container.NewBorder(nil, nil, container.NewVBox(fixedWidth(28, number)), nil, rich(l.text)))
	}
	done := widget.NewCheck("I've done this", nil)
	done.Checked = s.prepared[id]
	done.OnChanged = func(on bool) {
		if on {
			s.prepared[id] = true
		} else {
			delete(s.prepared, id)
		}
		s.refresh()
	}
	title := container.NewBorder(nil, nil, widget.NewIcon(primaryIcon("list")), nil, heading("First, set up "+subject, false))
	return tinted(container.NewVBox(title, steps,
		container.NewBorder(nil, nil, done, s.signInButton(step, s.prepared[id]))))
}
