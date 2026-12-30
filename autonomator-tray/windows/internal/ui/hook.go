package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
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

var hookTabs = []string{OverviewTab, RunsTab, MemoriesTab, SettingsTab}

const RunsShown = 50

type Hook struct {
	cli        cli.CLI
	win        fyne.Window
	async      Async
	after      After
	name       string
	now        func() time.Time
	confirm    func(title, message, action string, yes func())
	deleted    func()
	openStream func(string)

	openSettings func()
	llmProviders *llmProviders

	tab       string
	detail    *contract.HookView
	loadError string
	status    *contract.RunStatus
	rows      []contract.HookView

	settings []contract.SettingState
	errors   map[string]string

	history  *runHistory
	memories *memoryList

	review      *contract.HookView
	trustError  string
	slowTrust   bool
	accessOpen  bool
	triggerOpen bool

	turnOn  *turnOn
	resolve *resolve
	granter *granter

	signingIn   bool
	signInError string

	actionError string
	pending     *pendingAction

	bugs *bugReporter

	fire      *fire
	extraText string

	scroll *container.Scroll
}

func NewHook(c cli.CLI, win fyne.Window, async Async, name string, deleted func(), openStream func(string), openSettings func()) *Hook {
	r := &Hook{cli: c, win: win, async: async, after: Later, name: name, now: time.Now, deleted: deleted, openStream: openStream, openSettings: openSettings,
		tab: OverviewTab, errors: map[string]string{}}
	r.history = newRunHistory(c, async, name, func() time.Time { return r.now() }, r.refresh,
		func(msg string) { r.actionError = msg; r.refresh() })
	r.memories = newMemoryList(c, async, name, r.memoriesText, r.refresh)
	r.pending = newPendingAction(async, r.refresh)
	r.turnOn = newTurnOn(c, async, win, name, r.pending, r.actions, reviewOf(c, r.actions, hookReviewed), r.reload)
	r.granter = newGranter(c, async, r.refresh, r.loadDetail)
	r.bugs = newBugReporter(c, win, async, name, r.noun, r.actions, r.refresh, func(msg string) { r.actionError = msg; r.refresh() })
	r.llmProviders = newLLMProviders(r)
	r.confirm = confirmDialog(win)
	r.resolve = newResolve(c, win, async, name, r.actions, r.Load)
	r.fire = newFire(c, win, async, name, r.actions, func() string { return r.fireNote() }, r.extra, func() time.Time { return r.now() }, func() { r.history.load() })
	r.scroll = container.NewVScroll(container.NewVBox())
	return r
}

func (r *Hook) Content() fyne.CanvasObject { return r.scroll }

func (r *Hook) actions() []contract.Action {
	if r.detail == nil {
		return nil
	}
	return r.detail.Actions
}

func (r *Hook) fireNote() string {
	if r.detail == nil {
		return ""
	}
	return r.detail.FireNote
}

func (r *Hook) memoriesText() string {
	if r.detail == nil {
		return ""
	}
	return r.detail.MemoriesText
}

func (r *Hook) noun() string {
	if r.detail == nil {
		return ""
	}
	return r.detail.Noun
}

func (r *Hook) can(action string) bool { return cli.Can(r.actions(), action) }

func (r *Hook) label(action string) string {
	a, _ := cli.Find(r.actions(), action)
	return a.Label
}

func (r *Hook) act(action string, args ...string) func() error {
	return func() error { return r.cli.Act(nil, r.actions(), action, args...) }
}

func (r *Hook) Load() {
	r.read(r.loadSettings, nil)
	r.history.load()
}

func (r *Hook) tabs() []string {
	if r.can("memories") {
		return hookTabs
	}
	return []string{OverviewTab, RunsTab, SettingsTab}
}

func (r *Hook) Update(s *contract.RunStatus) {
	shown := shownChanged(r.status, s, r.now())
	r.status = s
	if shown {
		r.refresh()
	}
}

func (r *Hook) UpdateRows(rows []contract.HookView) {
	changed := r.rows != nil && rowChanged(r.rows, rows, r.name)
	r.rows = rows
	if changed {
		r.loadDetail()
		r.history.load()
		r.turnOn.statusChanged()
	}
}

func (r *Hook) ShowTab(tab string) {
	r.tab = tab
	r.refresh()
}

func (r *Hook) loadDetail() { r.read(nil, nil) }

func (r *Hook) reload(then func()) { r.read(r.loadSettings, then) }

func (r *Hook) read(local, then func()) {
	r.async(func() func() {
		d, err := r.cli.AutomationsShow(r.name)
		return func() {
			if err != nil {
				r.loadError = err.Error()
			} else {
				if r.detail == nil {
					r.fire.sample = d.SampleEvent
				}
				r.detail, r.loadError = &d, ""
				r.llmProviders.show(d.LLMProviders)
				r.granter.saw(d.Dependencies)
				if cli.Can(d.Actions, "edit") && local != nil {
					local()
				}
				if cli.Can(d.Actions, "memories") && !r.memories.loaded {
					r.memories.load()
				}
				r.readOpenedTrust()
			}
			r.refresh()
			if then != nil {
				then()
			}
		}
	})
}

func (r *Hook) loadSettings() {
	r.async(func() func() {
		list, err := r.cli.SettingsList(cli.SettingsListFlags{Routine: r.name})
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

func (r *Hook) ShowRun(id string) { r.showRun(id) }

func (r *Hook) showRun(id string) {
	r.tab = RunsTab
	r.history.open(id)
	r.refresh()
}

func (r *Hook) control(action string, label string, reload func(func()), then func(), args ...string) {
	r.pending.run(action, label, r.act(action, args...), reload, func(err error) {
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

func (r *Hook) runNow(action string) { r.control(action, "Starting…", r.reload, nil) }

func (r *Hook) runWithExtra(action string) {
	r.control(action, "Starting…", r.reload, nil, "--extra", r.extraText)
}

func (r *Hook) runButtons() []*widget.Button {
	run := offer(widget.NewButtonWithIcon(r.pending.title(r.label("run"), "run", "dry-run"), theme.MediaPlayIcon(),
		func() { r.runNow("run") }), r.can("run"))
	dryRun := fyne.NewMenuItem(r.label("dry-run"), func() { r.runNow("dry-run") })
	dryRun.Disabled = !r.can("dry-run")
	items := []*fyne.MenuItem{dryRun}
	if extra := r.extra(); extra != nil {
		items = append(items, fyne.NewMenuItem(extra.Label,
			func() { openRunWithExtra(r.win, *extra, r.can, r.label("dry-run"), &r.extraText, r.runWithExtra) }))
	}
	return []*widget.Button{run, menuButton(r.win, fyne.NewMenu("", items...))}
}

func (r *Hook) extra() *contract.ExtraView {
	if r.detail == nil {
		return nil
	}
	return r.detail.Extra
}

func (r *Hook) stop() { r.control("stop", "Stopping…", r.reload, nil) }

func (r *Hook) setPaused(paused bool) {
	action, label := "resume", "Resuming…"
	if paused {
		action, label = "pause", "Pausing…"
	}
	r.control(action, label, r.reload, r.history.load)
}

func (r *Hook) askDelete() {
	a, ok := cli.Find(r.actions(), "delete")
	if !ok || a.Confirm == nil {
		return
	}
	r.confirm(a.Confirm.Title, a.Confirm.Text, "Delete", func() {
		r.control("delete", "Deleting…", nil, r.deleted)
	})
}

func (r *Hook) set(key, value string) {
	r.apply(key, func() error {
		_, err := r.cli.SettingsSet(key, value)
		return err
	})
}

func (r *Hook) reset(key string) {
	r.apply(key, func() error {
		_, err := r.cli.SettingsReset(key)
		return err
	})
}

func (r *Hook) apply(key string, change func() error) {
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

func (r *Hook) wontRun(d contract.HookView) fyne.CanvasObject {
	if p := d.LLMProviders; p != nil && d.WontRun != "" && len(permissions(d.Dependencies, blocks)) == 0 {
		if slices.ContainsFunc(p.List, func(row contract.LLMProviderRow) bool { return row.RunsOn && len(row.Problems)+len(row.CantDo) > 0 }) {
			return nil
		}
		if len(p.Problems) > 0 {
			return r.llmProviders.banner(d.WontRun)
		}
	}
	return r.granter.banner(d.WontRun, d.Dependencies)
}

func (r *Hook) toggleAccess() {
	r.accessOpen = !r.accessOpen
	r.refresh()
	r.readOpenedTrust()
}

func (r *Hook) trustUnread() bool {
	return r.can("turn-on") && r.review == nil && r.trustError == ""
}

func (r *Hook) readOpenedTrust() {
	if !r.accessOpen || !r.trustUnread() {
		return
	}
	patiently(r.async, r.after, func() {
		r.slowTrust = true
		r.refresh()
	}, func() func() {
		read := r.readTrust()
		return func() {
			r.slowTrust = false
			read()
			r.refresh()
		}
	})
}

func (r *Hook) loadTrust() {
	r.async(func() func() {
		read := r.readTrust()
		return func() {
			read()
			r.refresh()
		}
	})
}

func (r *Hook) readTrust() func() {
	var review contract.HookView
	err := r.cli.Act(&review, r.actions(), "review")
	return func() {
		if err != nil {
			r.trustError = err.Error()
		} else {
			r.review, r.trustError = &review, ""
		}
	}
}

func (r *Hook) signIn() {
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

func (r *Hook) Resolve() { r.resolve.start() }

func (r *Hook) Review() { r.turnOn.startReview() }

func (r *Hook) refresh() {
	setContent(r.scroll, padded(16, 16, 16, 16, r.render()))
}

func (r *Hook) render() fyne.CanvasObject {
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
		if b := r.wontRun(*d); b != nil {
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

func (r *Hook) header() fyne.CanvasObject {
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

func (r *Hook) controls() fyne.CanvasObject {
	var buttons []*widget.Button
	if r.can("stop") {
		stop := widget.NewButtonWithIcon(r.pending.title(r.label("stop"), "stop"), theme.MediaStopIcon(), r.stop)
		stop.Importance = widget.DangerImportance
		buttons = append(buttons, stop)
	}
	if r.can("run") || r.can("dry-run") {
		buttons = append(buttons, r.runButtons()...)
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

func (r *Hook) overview() fyne.CanvasObject {
	box := container.NewVBox(card(false, r.statusRows()...))
	if d := r.detail; d != nil {
		if d.TriggerTitle != "" {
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

func (r *Hook) statusRows() []fyne.CanvasObject {
	rows := []fyne.CanvasObject{cardTitle("Status"), divider()}
	d := r.detail
	if d == nil {
		return append(rows, padded(0, 6, 0, 0, container.NewHBox()))
	}
	rows = append(rows, problemsRow(d.Problems)...)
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
	case d.NextRunText != "" && d.NextRunAt != nil:
		rows = append(rows, infoRow("Next run", widget.NewLabel(d.NextRunText)))
	case d.NextRunText != "":
		rows = append(rows, infoRow("Next run", quiet(d.NextRunText)))
	}
	if d.EachRunText != "" {
		rows = append(rows, infoRow("Each run", widget.NewLabel(d.EachRunText)))
	}
	return append(rows, padded(0, 6, 0, 0, container.NewHBox()))
}

func (r *Hook) trigger(d contract.HookView) []fyne.CanvasObject {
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
	head := container.NewBorder(nil, nil, nil, container.NewCenter(tags), heading(d.TriggerTitle, false))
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
	if d.PingURL != "" {
		rows = append(rows, infoRow("Ping URL", withCopy(selectable(d.PingURL), d.PingURL)))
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

func (r *Hook) access() []fyne.CanvasObject {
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
	if r.slowTrust {
		return append(objects, divider(), padded(8, 16, 0, 0, spinner()))
	}
	if r.trustUnread() {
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
		if c.Clipped != "" {
			row.Add(padded(0, 0, 24, 0, quiet(c.Clipped)))
		}
		rows = append(rows, padded(2, 2, 6, 6, row))
	}
	return container.NewVBox(head, card(true, rows...))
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

func (r *Hook) settingsView() fyne.CanvasObject {
	box := container.NewVBox()
	var shownAbove string
	if d := r.detail; d != nil && d.LLMProviders != nil {
		shownAbove = d.LLMProviders.Setting
		box.Add(r.llmProviders.view)
	}
	objects := []fyne.CanvasObject{cardTitle("Settings")}
	for _, e := range hookEntries(r.settings) {
		key := e.setting.Key
		if key == shownAbove {
			continue
		}
		objects = append(objects, divider(), settingRow(r.win, asListed(e.setting, e.label), r.errors[key], false,
			func(v string) { r.set(key, v) }, func() { r.reset(key) }))
	}
	box.Add(card(false, objects...))
	if d := r.detail; d != nil {
		box.Add(descriptionFile(r.file(*d)))
	}
	return box
}

func (r *Hook) file(d contract.HookView) sourceFile {
	return sourceFile{title: d.FileTitle, description: d.Description, path: d.Path, source: d.Source, folder: d.Folder,
		model: d.ModelText, defaultModel: d.ModelDefault, note: d.ReadOnlyNote}
}

func hookEntries(settings []contract.SettingState) []entry {
	var out []entry
	for _, g := range keyTree(settings) {
		out = append(out, g.entries...)
		for _, sub := range g.groups {
			out = append(out, sub.entries...)
		}
	}
	return out
}
