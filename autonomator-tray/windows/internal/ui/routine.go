package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	OverviewTab = "Overview"
	RunsTab     = "Runs"
	MemoriesTab = "Memories"
	SettingsTab = "Settings"
)

var routineTabs = []string{OverviewTab, RunsTab, MemoriesTab, SettingsTab}

const RunsShown = 50

type Routine struct {
	cli        cli.CLI
	win        fyne.Window
	async      Async
	section    string
	name       string
	now        func() time.Time
	confirm    func(title, message, action string, yes func())
	deleted    func()
	openStream func(string)

	tab       string
	detail    *contract.HookView
	loadError string
	status    *contract.RunStatus

	settings []contract.SettingState
	errors   map[string]string

	history  *runHistory
	memories *memoryList

	review      *contract.HookView
	trustError  string
	accessOpen  bool
	triggerOpen bool

	turnOn              *turnOn
	reviewWhenLoaded    bool
	resolve             *resolve
	granter             *granter
	watchingPermissions bool

	signingIn   bool
	signInError string

	actionError string
	pending     *pendingAction

	bugs *bugReporter

	fire *fire

	scroll *container.Scroll
}

func NewRoutine(c cli.CLI, win fyne.Window, async Async, section, name string, deleted func(), openStream func(string)) *Routine {
	r := &Routine{cli: c, win: win, async: async, section: section, name: name, now: time.Now, deleted: deleted, openStream: openStream,
		tab: OverviewTab, errors: map[string]string{}}
	r.history = newRunHistory(c, async, name, func() time.Time { return r.now() }, r.refresh,
		func(msg string) { r.actionError = msg; r.refresh() })
	r.memories = newMemoryList(c, async, name, r.refresh)
	r.pending = newPendingAction(async, r.refresh)
	r.turnOn = newTurnOn(c, async, win, name, r.pending, r.actions, r.standing, reviewOf(c, r.actions, routineReviewed), r.Load)
	r.granter = newGranter(c, async, r.refresh, r.loadDetail)
	r.bugs = newBugReporter(c, win, async, section, name, r.actions, r.refresh, func(msg string) { r.actionError = msg; r.refresh() })
	r.confirm = confirmDialog(win)
	r.resolve = newResolve(c, win, async, section, name, r.actions, r.Load)
	r.fire = newFire(c, win, async, name, r.actions, func() string { return r.fireNote() }, func() time.Time { return r.now() }, func() { r.history.load() })
	r.scroll = container.NewVScroll(container.NewVBox())
	r.refresh()
	return r
}

func (r *Routine) Content() fyne.CanvasObject { return r.scroll }

func (r *Routine) running() bool { return r.detail != nil && r.detail.Running }

func (r *Routine) actions() []contract.Action {
	if r.detail == nil {
		return nil
	}
	return r.detail.Actions
}

func (r *Routine) standing() (bool, []contract.DependencyRow) {
	if r.detail == nil {
		return false, nil
	}
	return r.detail.Trusted, r.detail.Dependencies
}

func (r *Routine) fireNote() string {
	if r.detail == nil {
		return ""
	}
	return r.detail.FireNote
}

func (r *Routine) hook() bool { return r.section == HooksSection }

func (r *Routine) can(action string) bool { return cli.Can(r.actions(), action) }

func (r *Routine) label(action string) string {
	a, _ := cli.Find(r.actions(), action)
	return a.Label
}

func (r *Routine) act(action string) func() error {
	return func() error { return r.cli.Act(nil, r.actions(), action) }
}

func (r *Routine) Load() {
	r.read(r.loadSettings)
	r.history.load()
	r.bugs.loadNoun()
}

func (r *Routine) tabs() []string {
	if r.can("memories") {
		return routineTabs
	}
	return []string{OverviewTab, RunsTab, SettingsTab}
}

func (r *Routine) Update(s *contract.RunStatus) {
	changed := entryChanged(r.status, s, r.name) || rowsChanged(r.status, s)
	shown := shownChanged(r.status, s, r.now())
	r.status = s
	busy := r.pending.busy()
	r.pending.settle()
	if shown || busy != r.pending.busy() {
		r.refresh()
	}
	if changed {
		r.loadDetail()
		r.history.load()
		r.turnOn.statusChanged()
	}
}

func (r *Routine) ShowTab(tab string) {
	r.tab = tab
	r.refresh()
}

func (r *Routine) loadDetail() { r.read(nil) }

func (r *Routine) read(local func()) {
	r.async(func() func() {
		d, err := r.cli.Routine(r.section, r.name)
		return func() {
			if err != nil {
				r.loadError = err.Error()
			} else {
				if r.detail == nil && d.On != nil {
					r.fire.sample = sampleEvent(*d.On)
				}
				r.detail, r.loadError = &d, ""
				r.pending.settle()
				r.granter.saw(d.Dependencies)
				r.watchPermissions()
				if cli.Can(d.Actions, "edit") && local != nil {
					local()
				}
				if cli.Can(d.Actions, "memories") && !r.memories.loaded {
					r.memories.load()
				}
				if r.reviewWhenLoaded {
					r.reviewWhenLoaded = false
					r.turnOn.startReview()
				}
				r.resolve.loaded()
			}
			r.refresh()
		}
	})
}

func (r *Routine) loadSettings() {
	r.async(func() func() {
		list, err := r.cli.RoutineSettings(r.name)
		return func() {
			if err != nil {
				r.loadError = err.Error()
			} else {
				r.settings = list
			}
			r.refresh()
		}
	})
}

func (r *Routine) ShowRun(id string) { r.showRun(id) }

func (r *Routine) showRun(id string) {
	r.tab = RunsTab
	r.history.open(id)
	r.refresh()
}

func (r *Routine) control(action, label string, until func() bool, work func() error, then func()) {
	r.pending.run(action, label, until, work, func(err error) {
		if err != nil {
			r.actionError = err.Error()
			return
		}
		r.actionError = ""
		if then != nil {
			then()
		}
	})
}

func (r *Routine) runNow(action string) {
	var before time.Time
	if d := r.detail; d != nil && d.LastRun != nil {
		before = d.LastRun.StartedAt
	}
	started := func() bool {
		d := r.detail
		return r.running() || (d != nil && d.LastRun != nil && !d.LastRun.StartedAt.Equal(before))
	}
	if action != "run" {
		started = nil
	}
	r.control(action, "Starting…", started, r.act(action), r.loadDetail)
}

func (r *Routine) stop() {
	r.control("stop", "Stopping…", func() bool { return !r.can("stop") }, r.act("stop"), r.loadDetail)
}

func (r *Routine) setPaused(paused bool) {
	action, label := "resume", "Resuming…"
	if paused {
		action, label = "pause", "Pausing…"
	}
	r.control(action, label, func() bool { return r.detail != nil && r.detail.Enabled != paused }, r.act(action), r.Load)
}

func (r *Routine) askDelete() {
	a, ok := cli.Find(r.actions(), "delete")
	if !ok || a.Confirm == nil {
		return
	}
	r.confirm(a.Confirm.Title, a.Confirm.Text, "Delete", func() {
		r.control("delete", "Deleting…", nil, r.act("delete"), r.deleted)
	})
}

func (r *Routine) set(key, value string) {
	r.apply(key, func() error {
		_, err := r.cli.SetSetting(key, value)
		return err
	})
}

func (r *Routine) reset(key string) {
	r.apply(key, func() error {
		_, err := r.cli.ResetSetting(key)
		return err
	})
}

func (r *Routine) apply(key string, change func() error) {
	r.async(func() func() {
		err := change()
		return func() {
			if err != nil {
				r.errors[key] = err.Error()
			} else {
				delete(r.errors, key)
			}
			r.loadSettings()
			r.loadDetail()
		}
	})
}

func (r *Routine) toggleAccess() {
	r.accessOpen = !r.accessOpen
	if r.accessOpen && r.review == nil && r.can("turn-on") {
		r.loadTrust()
	}
	r.refresh()
}

func (r *Routine) loadTrust() {
	r.async(func() func() {
		var review contract.HookView
		err := r.cli.Act(&review, r.actions(), "review")
		return func() {
			if err != nil {
				r.trustError = err.Error()
			} else {
				r.review, r.trustError = &review, ""
			}
			r.refresh()
		}
	})
}

func (r *Routine) signIn() {
	r.signingIn = true
	r.refresh()
	r.async(func() func() {
		err := r.cli.Act(nil, r.actions(), "sign-in")
		return func() {
			r.signingIn, r.signInError = false, ""
			if err != nil {
				r.signInError = err.Error()
			}
			r.loadDetail()
			if r.review != nil {
				r.loadTrust()
			}
			r.refresh()
		}
	})
}

func signInRow(signingIn bool, problem string, start func()) fyne.CanvasObject {
	box := container.NewVBox()
	if signingIn {
		box.Add(container.NewHBox(spinner(), quiet("Enter them on the page in your browser…")))
	} else {
		box.Add(container.NewHBox(widget.NewButton("Sign In…", start), quiet("Opens your browser to enter them.")))
	}
	if problem != "" {
		box.Add(errorRow(problem))
	}
	return box
}

func (r *Routine) Resolve() { r.resolve.request(r.detail != nil) }

func (r *Routine) Review() {
	if r.detail == nil {
		r.reviewWhenLoaded = true
		return
	}
	r.turnOn.startReview()
}

func (r *Routine) watchPermissions() {
	if r.watchingPermissions || !blocked(r.detail.Dependencies) {
		return
	}
	r.watchingPermissions = true
	pollPermissions(r.async, func() bool {
		r.watchingPermissions = r.detail != nil && blocked(r.detail.Dependencies)
		return r.watchingPermissions
	}, r.loadDetail)
}

func (r *Routine) refresh() {
	setContent(r.scroll, padded(16, 16, 16, 16, r.render()))
}

func (r *Routine) render() fyne.CanvasObject {
	box := container.NewVBox(r.header())
	if d := r.detail; d != nil {
		box.Objects = append(box.Objects, r.resolve.status(*d)...)
	}
	if r.actionError != "" {
		box.Add(errorRow(r.actionError))
	}
	if r.loadError != "" && r.detail == nil {
		box.Add(banner("Couldn't read "+r.name, r.loadError))
	}
	if d := r.detail; d != nil {
		if b := r.granter.banner(r.name, d.WontRun, d.Dependencies); b != nil {
			box.Add(b)
		}
	}
	box.Add(segmented(r.tabs(), r.tab, r.ShowTab, editTabs(r.can)...))
	switch r.tab {
	case RunsTab:
		box.Add(r.history.view())
	case MemoriesTab:
		box.Add(r.memories.view())
	case SettingsTab:
		box.Add(r.settingsView())
	default:
		box.Add(r.overview())
	}
	return box
}

func (r *Routine) header() fyne.CanvasObject {
	title := lines(pageTitle(r.name))
	var health string
	var running bool
	if d := r.detail; d != nil {
		health, running = d.Health, d.Running
		if d.Summary != "" {
			title.Add(headerSummary(d.Summary, d.Health == "error"))
		}
		if d.Remote != "" {
			title.Add(remoteNote(d.Remote))
		}
	}
	return detailHeader(health, running, title, r.controls(), r.resolve.offered())
}

func (r *Routine) controls() fyne.CanvasObject {
	var buttons []*widget.Button
	if r.can("stop") {
		stop := widget.NewButtonWithIcon(r.pending.title(r.label("stop"), "stop"), theme.MediaStopIcon(), r.stop)
		stop.Importance = widget.DangerImportance
		buttons = append(buttons, stop)
	}
	for _, action := range []string{"run", "dry-run"} {
		if r.can(action) {
			buttons = append(buttons, widget.NewButtonWithIcon(r.pending.title(r.label(action), action), theme.MediaPlayIcon(),
				func() { r.runNow(action) }))
		}
	}
	if r.can("fire") || r.can("fire-dry-run") {
		buttons = append(buttons, widget.NewButtonWithIcon(r.label("fire"), theme.MediaPlayIcon(), r.fire.open))
	}
	if r.resolve.offered() {
		buttons = append(buttons, r.resolve.button())
	}
	if r.detail != nil {
		buttons = append(buttons, toggle(r.turnOn, r.can, r.pending, r.setPaused))
	}
	if r.can("delete") {
		buttons = append(buttons, widget.NewButtonWithIcon(r.label("delete"), theme.DeleteIcon(), r.askDelete))
	}
	return buttonRow(buttons, r.pending.busy())
}

func (r *Routine) overview() fyne.CanvasObject {
	box := container.NewVBox(card(false, r.statusRows()...))
	if d := r.detail; d != nil {
		if r.hook() {
			box.Add(card(false, r.trigger(*d)...))
		}
		box.Add(card(false, r.access()...))
		if c := r.granter.card(d.Dependencies); c != nil {
			box.Add(c)
		}
	}
	box.Add(r.bugs.view())
	return box
}

func (r *Routine) statusRows() []fyne.CanvasObject {
	rows := []fyne.CanvasObject{cardTitle("Status"), divider()}
	d := r.detail
	if d == nil {
		return append(rows, padded(0, 6, 0, 0, container.NewHBox()))
	}
	for _, p := range d.Problems {
		if !p.Untrusted {
			rows = append(rows, infoRow(d.ProblemsTitle, errorRow(p.Text)))
		}
	}
	if last := d.LastRun; last == nil {
		rows = append(rows, infoRow("Last run", quiet("Never")))
	} else {
		at := "Waiting for its turn"
		if !last.StartedAt.IsZero() {
			at = when(last.StartedAt, r.now())
		}
		line := container.NewHBox(widget.NewLabel(at), outcomeTag(last.Outcome, last.Health))
		if last.Origin != "" {
			line.Add(tag(last.Origin, ""))
		}
		var show fyne.CanvasObject = container.NewHBox()
		if last.ID != "" {
			id := last.ID
			b := widget.NewButton("Show Run", func() { r.showRun(id) })
			b.Importance = widget.LowImportance
			show = b
		}
		content := []fyne.CanvasObject{container.NewBorder(nil, nil, line, show)}
		if last.Reason != "" {
			content = append(content, withCopy(selectableQuiet(last.Reason), last.Reason))
		}
		rows = append(rows, infoRow("Last run", content...))
	}
	switch {
	case d.NextRunAt != nil:
		rows = append(rows, infoRow("Next run", widget.NewLabel(when(*d.NextRunAt, r.now()))))
	case d.NextRunText != "":
		rows = append(rows, infoRow("Next run", quiet(d.NextRunText)))
	}
	if d.EachRunText != "" {
		rows = append(rows, infoRow("Each run", widget.NewLabel(d.EachRunText)))
	}
	return append(rows, padded(0, 6, 0, 0, container.NewHBox()))
}

func (r *Routine) trigger(d contract.HookView) []fyne.CanvasObject {
	var streams []contract.DependencyRow
	for _, row := range d.Dependencies {
		if row.Stream != nil {
			streams = append(streams, row)
		}
	}
	tags := container.NewHBox()
	for _, row := range streams {
		if w := row.Stream; w.Health != "ok" {
			tags.Add(tag(w.Name+": "+w.Summary, healthColours[w.Health]))
		}
	}
	head := container.NewBorder(nil, nil, nil, container.NewCenter(tags), heading("When it runs", false))
	if len(streams) == 0 && d.RateText == "" && d.StalenessText == "" {
		return []fyne.CanvasObject{lines(head, secondary(d.When))}
	}
	rows := []fyne.CanvasObject{newDisclosure(r.triggerOpen, false, func() {
		r.triggerOpen = !r.triggerOpen
		r.refresh()
	}, lines(head, secondary(d.When)))}
	if !r.triggerOpen {
		return rows
	}
	rows = append(rows, divider())
	for _, row := range streams {
		w := row.Stream
		name := w.Name
		link := widget.NewButton(name, func() { r.openStream(name) })
		link.Importance = widget.LowImportance
		rows = append(rows, infoRow("Stream", container.NewHBox(link, tag(w.Summary, healthColours[w.Health])), secondary(w.ModeText)))
	}
	if on := d.On; on != nil && on.Type != "" {
		rows = append(rows, infoRow("Events", container.NewVBox(text(cmp.Or(on.Label, on.Type)), secondary(on.Type))))
	}
	if d.BatchText != "" {
		rows = append(rows, infoRow("Batches", text(d.BatchText)))
	}
	if d.StalenessText != "" {
		rows = append(rows, infoRow("Staleness", text(d.StalenessText)))
	}
	if d.RateText != "" {
		rows = append(rows, infoRow("Rate", text(d.RateText)))
	}
	return append(rows, padded(0, 6, 0, 0, container.NewHBox()))
}

func (r *Routine) access() []fyne.CanvasObject {
	d := r.detail
	state := tag("Trusted", successColour)
	if !d.Trusted {
		state = tag("Not trusted", theme.ColorNameWarning)
	}
	objects := []fyne.CanvasObject{newDisclosure(r.accessOpen, false, r.toggleAccess,
		container.NewBorder(nil, nil, nil, state, heading(d.AccessTitle, false)))}
	if !r.accessOpen {
		return objects
	}
	objects = append(objects, divider())
	review := *d
	if r.review != nil {
		review = *r.review
	}
	var signIn fyne.CanvasObject
	if r.can("sign-in") {
		signIn = signInRow(r.signingIn, r.signInError, r.signIn)
	}
	objects = append(objects, reach(review, signIn)...)
	if r.trustError != "" {
		objects = append(objects, padded(0, 8, rowInset, rowInset, errorRow(r.trustError)))
	}
	return append(objects, padded(0, 6, 0, 0, container.NewHBox()))
}

func toolCalls(res *contract.AgentResult, open bool, toggle func()) fyne.CanvasObject {
	calls := res.Calls
	if len(calls) == 0 {
		for _, w := range res.Writes {
			calls = append(calls, contract.ToolCall{Tool: w.Tool, Args: w.Args, Write: true, Error: w.Error})
		}
	}
	if len(calls) == 0 {
		return container.NewHBox()
	}
	writes, failed := 0, 0
	for _, c := range calls {
		if c.Write {
			writes++
		}
		if c.Error != "" {
			failed++
		}
	}
	title := plural(len(calls), "tool call", "tool calls")
	if writes > 0 {
		title += ", " + plural(writes, "write", "writes")
	}
	if failed > 0 {
		title += ", " + itoa(failed) + " failed"
	}
	head := newDisclosure(open, false, toggle, quiet(title))
	if !open {
		return head
	}
	var rows []fyne.CanvasObject
	for i, c := range calls {
		if i > 0 {
			rows = append(rows, divider())
		}
		name := widget.NewLabelWithStyle(fmt.Sprintf("%d  %s", i+1, c.Tool), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
		line := container.NewHBox(name)
		if c.Write {
			name.Importance = widget.WarningImportance
			line.Add(tag("write", theme.ColorNameWarning))
		}
		if c.Intercepted {
			line.Add(tag("intercepted", theme.ColorNamePrimary))
		}
		if c.At != nil {
			line.Add(quiet(c.At.Local().Format("15:04:05")))
		}
		row := container.NewVBox(line)
		for _, a := range arguments(c.Args) {
			arg := widget.NewLabelWithStyle(a, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			arg.Wrapping = fyne.TextWrapBreak
			arg.SizeName = captionSize
			arg.Selectable = true
			row.Add(padded(-8, -4, 24, 0, withCopy(arg, a)))
		}
		switch {
		case c.Error != "":
			row.Add(padded(0, 0, 24, 0, errorRow(c.Error)))
		case c.Result != "":
			out := widget.NewLabelWithStyle("→ "+c.Result, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			out.Wrapping = fyne.TextWrapBreak
			out.SizeName = captionSize
			out.Selectable = true
			row.Add(padded(-8, -4, 24, 0, withCopy(out, c.Result)))
		}
		if note := clippedText(c); note != "" {
			row.Add(padded(0, 0, 24, 0, quiet(note)))
		}
		rows = append(rows, padded(2, 2, 6, 6, row))
	}
	return container.NewVBox(head, card(true, rows...))
}

func clippedText(c contract.ToolCall) string {
	if !c.Truncated {
		return ""
	}
	kept := len(c.Result)
	if c.Error != "" {
		kept = len(c.Error)
	}
	if c.ResultSize <= 0 {
		return "Clipped: the run's record keeps only so much."
	}
	return "Clipped: " + byteSize(kept) + " of " + byteSize(c.ResultSize) + " kept."
}

func byteSize(n int) string {
	if n < 1024 {
		return itoa(n) + " bytes"
	}
	return itoa((n+512)/1024) + " KiB"
}

func arguments(args map[string]any) []string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		v, ok := args[k].(string)
		if !ok {
			b, _ := json.Marshal(args[k])
			v = string(b)
		}
		out = append(out, k+": "+v)
	}
	return out
}

func (r *Routine) settingsView() fyne.CanvasObject {
	objects := []fyne.CanvasObject{cardTitle("Settings")}
	for _, e := range routineEntries(r.settings) {
		key := e.setting.Key
		objects = append(objects, divider(), settingRow(r.win, e.setting, e.label, r.errors[key], false,
			func(v string) { r.set(key, v) }, func() { r.reset(key) }))
	}
	box := container.NewVBox(card(false, objects...))
	if d := r.detail; d != nil {
		box.Add(descriptionFile(r.file(*d)))
	}
	return box
}

func (r *Routine) file(d contract.HookView) sourceFile {
	f := sourceFile{title: d.FileTitle, description: d.Description, path: d.Path, source: d.Source, folder: d.Folder,
		model: cmp.Or(d.AgentModel, d.Model)}
	if edit, ok := cli.Find(d.Actions, "edit"); ok {
		f.update = r.cli.Command + " " + strings.Join(edit.Command, " ") + " --from <file>"
	}
	return f
}

func routineEntries(settings []contract.SettingState) []entry {
	var out []entry
	for _, g := range keyTree(settings) {
		out = append(out, g.entries...)
		for _, sub := range g.groups {
			out = append(out, sub.entries...)
		}
	}
	return out
}
