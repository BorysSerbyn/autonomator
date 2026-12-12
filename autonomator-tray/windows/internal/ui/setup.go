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
	openRoutine func(routine string)

	steps     []contract.SetupStep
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
	reviews         map[string]contract.HookView
	granter         *granter
	autoStarted     map[string]bool
	generation      int

	scroll *container.Scroll
}

func NewSetup(c cli.CLI, win fyne.Window, async Async, openRoutine func(string)) *Setup {
	s := &Setup{
		cli: c, win: win, async: async, openRoutine: openRoutine,
		errors: map[string]string{}, working: map[string]bool{}, toggled: map[string]bool{},
		chosen: map[string]bool{}, projects: map[string]bool{}, prepared: map[string]bool{},
		values: map[string]map[string]string{}, reviews: map[string]contract.HookView{}, autoStarted: map[string]bool{},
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
			changed := !s.loaded || !reflect.DeepEqual(out, contract.SetupOutput{Steps: s.steps, Done: s.done, Remaining: s.remaining})
			if err != nil {
				s.loadError = err.Error()
			} else {
				s.steps, s.done, s.remaining, s.loadError = out.Steps, out.Done, out.Remaining, ""
				for _, step := range out.Steps {
					if s.isOpen(step) {
						s.prepare(step)
					}
				}
				for _, step := range out.Steps {
					if step.Auto && !step.Done && !s.autoStarted[stepID(step)] {
						s.autoStarted[stepID(step)] = true
						s.act(step)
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
	case "turn-on":
		if step.Subject != "" {
			s.review(step)
		}
	}
}

func (s *Setup) act(step contract.SetupStep) {
	switch step.Step {
	case "mcp":
		s.connectClaudeCode(step)
	case "usage":
		s.setUpUsage(step)
	}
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

func (s *Setup) signIn(step contract.SetupStep) {
	if step.SignIn == "" {
		return
	}
	s.run(step, func() error { return s.cli.SignIn(step.SignIn) }, nil)
}

func (s *Setup) review(step contract.SetupStep) {
	s.async(func() func() {
		r, err := s.cli.TrustCheck(step.Subject)
		return func() {
			if err != nil {
				s.errors[stepID(step)] = err.Error()
			} else {
				s.granter.saw(r.Permissions)
				if was, ok := s.reviews[step.Subject]; ok && reflect.DeepEqual(was, r) {
					return
				}
				s.reviews[step.Subject] = r
			}
			s.refresh()
		}
	})
}

func (s *Setup) turnOn(step contract.SetupStep) {
	actions := s.reviews[step.Subject].Actions
	s.run(step, func() error { return s.cli.Act(nil, actions, "turn-on") }, nil)
}

func (s *Setup) connectClaudeCode(step contract.SetupStep) {
	s.run(step, s.cli.ConnectClaudeCode, nil)
}

func (s *Setup) setUpUsage(step contract.SetupStep) {
	s.run(step, s.cli.InstallStatusLine, nil)
}

func (s *Setup) openApp(step contract.SetupStep) {
	s.run(step, func() error { return s.cli.OpenApp(step.Subject) }, nil)
}

func (s *Setup) refresh() {
	setContent(s.scroll, padded(16, 16, 16, 16, s.render()))
}

func (s *Setup) render() fyne.CanvasObject {
	box := container.NewVBox(s.header())
	if s.loadError != "" {
		box.Add(banner("Couldn't read setup", s.loadError))
	}
	for _, g := range groupSteps(s.steps) {
		if g.single() {
			box.Add(card(false, s.stepView(g.steps[0], true)))
		} else {
			box.Add(card(false, s.groupView(g)...))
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

type stepGroup struct {
	kind  string
	steps []contract.SetupStep
}

func groupSteps(steps []contract.SetupStep) []stepGroup {
	var groups []stepGroup
	for _, step := range steps {
		if n := len(groups); n > 0 && groups[n-1].kind == step.Step {
			groups[n-1].steps = append(groups[n-1].steps, step)
		} else {
			groups = append(groups, stepGroup{kind: step.Step, steps: []contract.SetupStep{step}})
		}
	}
	return groups
}

func (g stepGroup) id() string { return "group:" + g.kind }

func (g stepGroup) allDone() bool {
	for _, step := range g.steps {
		if !step.Done {
			return false
		}
	}
	return true
}

func (g stepGroup) single() bool {
	return len(g.steps) == 1 && slices.Contains([]string{"templates", "backend", "usage", "mcp"}, g.kind)
}

func (g stepGroup) title() string {
	switch g.kind {
	case "templates":
		return "Templates"
	case "backend":
		return "Model backend"
	case "usage":
		return "Plan usage"
	case "mcp":
		return "Claude Code"
	case "routine":
		return "Routines to fix"
	case "sign-in":
		return "Sign-ins"
	case "turn-on":
		return "Turn on routines"
	case "app":
		return "Apps to keep running"
	}
	return g.kind
}

func (g stepGroup) progress() string {
	done := 0
	for _, step := range g.steps {
		if step.Done {
			done++
		}
	}
	of := fmt.Sprintf("%d of %d", done, len(g.steps))
	switch g.kind {
	case "routine":
		switch left := len(g.steps) - done; left {
		case 0:
			return "All fixed"
		case 1:
			return "1 to fix"
		default:
			return fmt.Sprintf("%d to fix", left)
		}
	case "sign-in":
		return of + " signed in"
	case "turn-on":
		return of + " on"
	case "app":
		return of + " running"
	}
	return of + " done"
}

func (s *Setup) groupView(g stepGroup) []fyne.CanvasObject {
	open, ok := s.toggled[g.id()]
	if !ok {
		open = !g.allDone()
	}
	progress := widget.NewLabel(g.progress())
	if g.allDone() {
		progress.Importance = widget.LowImportance
	}
	trailing := container.NewHBox(progress)
	if g.allDone() {
		trailing.Objects = append([]fyne.CanvasObject{container.NewCenter(sized(18, doneMark()))}, trailing.Objects...)
	}
	objects := []fyne.CanvasObject{newDisclosure(open, true, func() {
		s.toggled[g.id()] = !open
		s.refresh()
	}, container.NewBorder(nil, nil, nil, trailing, heading(g.title(), true)))}
	if !open {
		return objects
	}
	for _, step := range g.steps {
		objects = append(objects, divider())
		if step.Step == "turn-on" {
			objects = append(objects, s.stepView(step, false))
		} else {
			objects = append(objects, s.stepRow(step))
		}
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
	if a := s.action(step); a != nil {
		body.Add(a)
	}
	if step.SignIn != "" {
		body.Add(s.signInButton(step, true))
	}
	if msg := s.errors[stepID(step)]; msg != "" {
		body.Add(errorRow(msg))
	}
	return container.NewVBox(row, padded(0, 14, 60, rowInset, body))
}

func (s *Setup) action(step contract.SetupStep) fyne.CanvasObject {
	id := stepID(step)
	switch step.Step {
	case "templates":
		return s.templatePicker(step)
	case "backend":
		return s.backendPicker(step)
	case "turn-on":
		if r, ok := s.reviews[step.Subject]; ok {
			var turnOn func()
			if !step.Done {
				turnOn = func() { s.turnOn(step) }
			}
			rows := s.granter.rows(cli.BlockingPermissions(r.Permissions))
			if wontRun := cli.WontRunText(r.Permissions); wontRun != "" {
				rows = append(rows, padded(0, 0, rowInset-8, rowInset-8, secondary(wontRun)))
			}
			for _, need := range r.SignIns {
				n := need.Name
				signIn := s.button("Sign In…", step, func() { s.run(step, func() error { return s.cli.SignIn(n) }, nil) })
				rows = append(rows, padded(4, 0, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, signIn,
					widget.NewLabel(n+" needs signing in"))))
			}
			return card(true, append(rows, trustReview(r, cli.ConfirmTitle(r), "", turnOn, s.working[id], nil)...)...)
		}
		if s.errors[id] == "" {
			return spinner()
		}
	case "usage":
		if !step.Done {
			return s.button("Set Up", step, func() { s.setUpUsage(step) })
		}
	case "mcp":
		if !step.Done {
			return s.button("Connect", step, func() { s.connectClaudeCode(step) })
		}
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
	if !step.Done && prepare == "" {
		switch {
		case step.Step == "sign-in" && step.SignIn != "":
			trailing.Add(s.signInButton(step, true))
		case step.Step == "routine" && step.Subject != "":
			routine := step.Subject
			trailing.Add(container.NewCenter(widget.NewButton("Open "+routine+"…", func() { s.openRoutine(routine) })))
		case step.Step == "app" && step.Subject != "":
			trailing.Add(container.NewCenter(s.button("Open", step, func() { s.openApp(step) })))
		}
	}
	trailing.Add(container.NewCenter(s.stepTags(step)))
	head := container.NewBorder(nil, nil, container.NewCenter(mark(step)), trailing, stepText(step, false, true))
	box := container.NewVBox(newCopyArea(head, copyItem{"Copy Status", step.Status}))
	if prepare != "" {
		box.Add(padded(4, 0, 28, 0, s.preparation(step, prepare)))
	}
	if msg := s.errors[stepID(step)]; msg != "" {
		box.Add(padded(0, 0, 28, 0, errorRow(msg)))
	}
	return padded(4, 4, rowInset+20, rowInset, box)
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
	label := "Sign In…"
	if step.Step == "backend" {
		label = "Enter API Key…"
	}
	b := widget.NewButton(label, func() { s.signIn(step) })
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
	if w := t.WithStream; w != nil && !w.Installed {
		about.Add(secondary("Comes with the stream " + w.Name + " (" + w.ID + "), installed with it"))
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

func trustReview(r contract.HookView, action, note string, do func(), working bool, signIn fyne.CanvasObject) []fyne.CanvasObject {
	if r.Program != nil {
		return reviewButton(append(programRows(*r.Program, signIn), changedRows(r.Changes)...), action, note, do, working)
	}
	writes := map[string]bool{}
	for _, t := range r.CheckedTools {
		if !t.ReadOnly {
			writes[t.Name] = true
		}
	}
	tools := []fyne.CanvasObject{chips(r.Tools, writes)}
	if len(writes) > 0 {
		tools = append(tools, secondary("Tinted tools write (they're intercepted in dry runs)."))
	}
	objects := []fyne.CanvasObject{
		padded(6, 0, 0, 0, infoRow("Servers", chips(r.Servers, nil))),
		infoRow("Tools", tools...),
	}
	if len(r.BuiltinTools) > 0 {
		objects = append(objects, infoRow("Built-in tools", chips(r.BuiltinTools, nil)))
	}
	if r.Folder != "" {
		folder := widget.NewLabel(r.Folder)
		folder.TextStyle = fyne.TextStyle{Monospace: true}
		folder.Wrapping = fyne.TextWrapBreak
		objects = append(objects, infoRow("Folder", folder))
	}
	return reviewButton(append(objects, changedRows(r.Changes)...), action, note, do, working)
}

func changedRows(changed []string) []fyne.CanvasObject {
	if len(changed) == 0 {
		return nil
	}
	var changes []fyne.CanvasObject
	for _, c := range changed {
		changes = append(changes, text(c))
	}
	return []fyne.CanvasObject{infoRow("Changed", changes...)}
}

func reviewButton(objects []fyne.CanvasObject, action, note string, do func(), working bool) []fyne.CanvasObject {
	if do != nil {
		b := widget.NewButton(action, do)
		b.Importance = widget.HighImportance
		if working {
			b.Disable()
		}
		row := right(b)
		if note != "" {
			row = container.NewBorder(nil, nil, nil, container.NewCenter(b), secondary(note))
		}
		objects = append(objects, divider(), padded(4, 4, rowInset, rowInset-8, row))
	}
	return append(objects, padded(0, 6, 0, 0, container.NewHBox()))
}
