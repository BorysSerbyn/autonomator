package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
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

func NewRoutine(c cli.CLI, win fyne.Window, async Async, name string, deleted func(), openStream func(string)) *Routine {
	r := &Routine{cli: c, win: win, async: async, name: name, now: time.Now, deleted: deleted, openStream: openStream,
		tab: OverviewTab, errors: map[string]string{}}
	r.history = newRunHistory(c, async, name, func() time.Time { return r.now() }, r.refresh,
		func(msg string) { r.actionError = msg; r.refresh() })
	r.memories = newMemoryList(c, async, name, r.refresh)
	r.pending = newPendingAction(async, r.refresh)
	r.turnOn = newTurnOn(c, async, win, name, r.pending, r.actions, func() bool { return r.detail != nil && r.detail.Trusted }, r.summary, r.Load)
	r.granter = newGranter(c, async, r.refresh, r.loadDetail)
	r.bugs = newBugReporter(c, win, async, name, r.actions, r.noun, r.refresh, func(msg string) { r.actionError = msg; r.refresh() })
	r.confirm = confirmDialog(win)
	r.resolve = newResolve(c, win, async, name, r.actions, r.Load)
	r.fire = newFire(c, win, async, name, func() *contract.HookView { return r.detail }, func() time.Time { return r.now() },
		func() { r.history.load() })
	r.scroll = container.NewVScroll(container.NewVBox())
	r.refresh()
	return r
}

func (r *Routine) Content() fyne.CanvasObject { return r.scroll }

func (r *Routine) entry() *contract.RunStatusEntry { return cli.RoutineEntry(r.status, r.name) }

func (r *Routine) lastRun() *contract.RunStatusRun {
	if e := r.entry(); e != nil && e.LastRun != nil {
		return e.LastRun
	}
	if r.detail != nil {
		return r.detail.LastRun
	}
	return nil
}

func (r *Routine) running() bool {
	_, catchingUp := r.occurrences()
	return catchingUp != nil || cli.InProgress(r.lastRun())
}

func (r *Routine) actions() []contract.Action {
	if r.detail == nil {
		return nil
	}
	return r.detail.Actions
}

func (r *Routine) can(action string) bool { return cli.Can(r.actions(), action) }

func (r *Routine) act(action string) func() error {
	return func() error { return r.cli.Act(nil, r.actions(), action) }
}

func (r *Routine) hears() *contract.On {
	if r.detail == nil {
		return nil
	}
	return r.detail.On
}

func (r *Routine) noun() string {
	if r.hears() != nil {
		return "hook"
	}
	return "routine"
}

func (r *Routine) Load() {
	r.read(r.loadSettings)
	r.history.load()
}

func (r *Routine) isProgram() bool { return r.detail != nil && r.detail.Program != nil }

func (r *Routine) tabs() []string {
	if !r.isProgram() {
		return routineTabs
	}
	return []string{OverviewTab, RunsTab, SettingsTab}
}

func (r *Routine) Update(s *contract.RunStatus) {
	var before, after contract.RunStatusEntry
	if e := r.entry(); e != nil {
		before = *e
	}
	rows := rowsChanged(r.status, s)
	shown := shownChanged(r.status, s, r.now())
	r.status = s
	if e := r.entry(); e != nil {
		after = *e
	}
	busy := r.pending.busy()
	r.pending.settle()
	if shown || busy != r.pending.busy() {
		r.refresh()
	}
	if !reflect.DeepEqual(before, after) || rows {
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
		d, err := r.cli.Routine(r.name)
		return func() {
			if err != nil {
				r.loadError = err.Error()
			} else {
				if r.detail == nil && d.On != nil {
					r.fire.sample = sampleEvent(*d.On)
				}
				r.detail, r.loadError = &d, ""
				r.pending.settle()
				r.granter.saw(d.Permissions)
				r.watchPermissions()
				if cli.Can(d.Actions, "edit") {
					if local != nil {
						local()
					}
					if d.Program == nil && !r.memories.loaded {
						r.memories.load()
					}
				}
				if r.reviewWhenLoaded {
					r.reviewWhenLoaded = false
					if cli.Can(d.Actions, "turn-on") {
						r.turnOn.startReview()
					}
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

func (r *Routine) runNow(dryRun bool) {
	var before time.Time
	if e := r.entry(); e != nil && e.LastRun != nil {
		before = e.LastRun.StartedAt
	}
	started := func() bool {
		e := r.entry()
		return r.running() || (e != nil && e.LastRun != nil && !e.LastRun.StartedAt.Equal(before))
	}
	if dryRun {
		r.control("dry-run", "Starting dry run…", nil, func() error { return r.cli.Act(nil, r.actions(), "dry-run") }, nil)
		return
	}
	r.control("run", "Starting…", started, r.act("run"), nil)
}

func (r *Routine) stop() {
	r.control("stop", "Stopping…", func() bool { return !r.running() }, r.act("stop"), nil)
}

func (r *Routine) setPaused(paused bool) {
	action, label := "resume", "Resuming…"
	if paused {
		action, label = "pause", "Pausing…"
	}
	r.control(action, label, func() bool { return r.detail != nil && r.detail.Enabled != paused }, r.act(action), r.Load)
}

func (r *Routine) askDelete() {
	what := "Its file, settings, trust and memories are deleted. Its run history is kept."
	switch d := r.detail; {
	case d != nil && d.Program != nil && d.Folder != "":
		what = "Its copy, settings, trust and secrets are deleted. Its run history and data folder are kept."
	case d != nil && d.Program != nil:
		what = "Its copy, settings, trust and secrets are deleted. Its run history is kept."
	}
	r.confirm("Delete "+r.name+"?", what, "Delete", func() {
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
		err := r.cli.SignInWith(r.actions())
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

func (r *Routine) signInRow() fyne.CanvasObject {
	return signInRow(r.signingIn, r.signInError, r.signIn)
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

func (r *Routine) occurrences() (int, *contract.RunStatusCatchingUp) {
	return occurrences(r.entry(), r.detail)
}

func (r *Routine) Review() {
	if r.detail == nil {
		r.reviewWhenLoaded = true
		return
	}
	if r.can("turn-on") {
		r.turnOn.startReview()
	}
}

func (r *Routine) watchPermissions() {
	if r.watchingPermissions || len(cli.BlockingPermissions(r.detail.Permissions)) == 0 {
		return
	}
	r.watchingPermissions = true
	pollPermissions(r.async, func() bool {
		r.watchingPermissions = r.detail != nil && len(cli.BlockingPermissions(r.detail.Permissions)) > 0
		return r.watchingPermissions
	}, r.loadDetail)
}

func (r *Routine) summary() string {
	d := r.detail
	if d == nil {
		return ""
	}
	var parts []string
	if d.Description != "" {
		parts = append(parts, strings.TrimSuffix(d.Description, ".")+".")
	}
	if d.ScheduleText != "" {
		parts = append(parts, "Runs: "+d.ScheduleText+".")
	}
	if d.On != nil {
		parts = append(parts, "It runs when "+onPhrase(*d.On)+".")
	}
	return strings.Join(parts, " ")
}

func (r *Routine) refresh() {
	setContent(r.scroll, padded(16, 16, 16, 16, r.render()))
}

func (r *Routine) render() fyne.CanvasObject {
	box := container.NewVBox(r.header())
	box.Objects = append(box.Objects, r.resolve.status(r.occurrences())...)
	if d := r.detail; d != nil && d.Program != nil && r.can("dry-run") && !r.running() {
		note := widget.NewRichText(&widget.TextSegment{Text: dryRunNote(*d.Program), Style: widget.RichTextStyle{
			ColorName: theme.ColorNamePlaceHolder, SizeName: theme.SizeNameCaptionText, Alignment: fyne.TextAlignTrailing}})
		note.Wrapping = fyne.TextWrapWord
		box.Add(note)
	}
	if r.actionError != "" {
		box.Add(errorRow(r.actionError))
	}
	if r.loadError != "" && r.detail == nil {
		box.Add(banner("Couldn't read "+r.name, r.loadError))
	}
	if d := r.detail; d != nil {
		if b := r.granter.banner(r.name, d.Permissions); b != nil {
			box.Add(b)
		}
	}
	box.Add(segmented(r.tabs(), r.tab, r.ShowTab, editTabs(r.can)...))
	switch r.tab {
	case RunsTab:
		box.Add(r.history.view())
	case MemoriesTab:
		if r.isProgram() {
			box.Add(r.overview())
			break
		}
		box.Add(r.memories.view())
	case SettingsTab:
		box.Add(r.settingsView())
	default:
		box.Add(r.overview())
	}
	return box
}

func (r *Routine) header() fyne.CanvasObject {
	var health, summary string
	var running bool
	if d := r.detail; d != nil {
		health, summary, running = d.Health, d.Summary, d.Running
	}
	health, summary, running = standing(r.entry(), health, summary, running)
	title := lines(pageTitle(r.name))
	if summary != "" {
		title.Add(headerSummary(summary, health == "error"))
	}
	if d := r.detail; d != nil && d.Remote != "" {
		title.Add(remoteNote(d.Remote))
	}
	return detailHeader(health, running, title, r.controls(), r.resolve.offered())
}

func (r *Routine) controls() fyne.CanvasObject {
	var buttons []*widget.Button
	switch {
	case r.running():
		stop := offer(widget.NewButtonWithIcon(r.pending.title("Stop", "stop"), theme.MediaStopIcon(), r.stop), r.can("stop"))
		stop.Importance = widget.DangerImportance
		buttons = append(buttons, stop)
	case r.hears() != nil:
		buttons = append(buttons, offer(widget.NewButtonWithIcon("Fire…", theme.MediaPlayIcon(), r.fire.open), r.can("fire") || r.can("fire-dry-run")))
	default:
		run := offer(widget.NewButtonWithIcon(r.pending.title("Run Now", "run"), theme.MediaPlayIcon(), func() { r.runNow(false) }), r.can("run"))
		buttons = append(buttons, run, offer(widget.NewButton(r.pending.title("Dry Run", "dry-run"), func() { r.runNow(true) }), r.can("dry-run")))
	}
	if r.resolve.offered() {
		buttons = append(buttons, r.resolve.button())
	}
	if d := r.detail; d != nil {
		buttons = append(buttons, toggle(r.can, r.pending, r.turnOn.title(), r.turnOn.start, r.setPaused))
	}
	buttons = append(buttons, offer(widget.NewButtonWithIcon("Delete…", theme.DeleteIcon(), r.askDelete), r.can("delete")))
	return buttonRow(buttons, r.pending.busy())
}

func (r *Routine) overview() fyne.CanvasObject {
	box := container.NewVBox(card(false, r.statusRows()...))
	if r.detail != nil {
		if on := r.hears(); on != nil {
			box.Add(card(false, r.trigger(*on)...))
		}
		box.Add(card(false, r.access()...))
		if c := r.granter.card(r.detail.Permissions); c != nil {
			box.Add(c)
		}
	}
	box.Add(r.bugs.view())
	return box
}

func (r *Routine) statusRows() []fyne.CanvasObject {
	e := r.entry()
	rows := []fyne.CanvasObject{cardTitle("Status"), divider()}
	problem := ""
	switch {
	case r.detail != nil:
		problem = r.detail.Problem
	case e != nil:
		problem = e.Problem
	}
	if problem != "" {
		rows = append(rows, infoRow("Can't run", errorRow(problem)))
	}
	last := r.lastRun()
	if last == nil {
		rows = append(rows, infoRow("Last run", quiet("Never")))
	} else {
		at := "Waiting for its turn"
		if !last.StartedAt.IsZero() {
			at = when(last.StartedAt, r.now())
		}
		line := container.NewHBox(widget.NewLabel(at), outcomeTag(last.Outcome))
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
	if r.hears() == nil {
		rows = append(rows, r.nextRunRow(e))
	}
	if d := r.detail; d != nil {
		rows = append(rows, eachRunRows(*d)...)
	}
	return append(rows, padded(0, 6, 0, 0, container.NewHBox()))
}

func (r *Routine) trigger(on contract.On) []fyne.CanvasObject {
	d := r.detail
	line := lines(heading("When it runs", false), secondary(onText(on)))
	tags := container.NewHBox()
	if w := d.Stream; w != nil {
		if !w.Enabled {
			tags.Add(tag(w.Name+" paused", ""))
		}
		if w.Error != "" {
			tags.Add(tag(w.Name+" failing", theme.ColorNameError))
		}
	} else {
		tags.Add(tag("No stream "+on.Stream, theme.ColorNameError))
	}
	rows := []fyne.CanvasObject{newDisclosure(r.triggerOpen, false, func() {
		r.triggerOpen = !r.triggerOpen
		r.refresh()
	}, container.NewBorder(nil, nil, nil, container.NewCenter(tags), line))}
	if w := d.Stream; w != nil && w.Error != "" {
		failing := []fyne.CanvasObject{errorRow(w.Error)}
		if w.ErrorAt != nil {
			failing = append(failing, secondary("Since "+when(*w.ErrorAt, r.now())))
		}
		rows = append(rows, infoRow("Stream", failing...))
	}
	if !r.triggerOpen {
		return rows
	}
	rows = append(rows, divider())
	if w := d.Stream; w != nil {
		name := w.Name
		link := widget.NewButton(name, func() { r.openStream(name) })
		link.Importance = widget.LowImportance
		line := container.NewHBox(link)
		for _, t := range streamTags(*w) {
			line.Add(t)
		}
		rows = append(rows, infoRow("Stream", line, secondary(modeText(*w))))
	} else {
		missing := text("There's no stream by that name.")
		missing.Importance = widget.DangerImportance
		rows = append(rows, infoRow("Stream", mono(on.Stream), missing))
	}
	switch {
	case on.Type == "":
		rows = append(rows, infoRow("Events", text("Every type")))
	case on.Label != "":
		rows = append(rows, infoRow("Events", container.NewVBox(text(on.Label), secondary(on.Type))))
	default:
		rows = append(rows, infoRow("Events", mono(on.Type)))
	}
	if d.Program == nil {
		batch := "One run per event."
		if d.Batch {
			batch = "One run gets every event that waited for it."
		}
		rows = append(rows, infoRow("Batches", text(batch)))
	}
	rate := plural(d.Rate, "run", "runs")
	return append(rows,
		infoRow("Staleness", text("Events older than "+d.Staleness+" are dropped.")),
		infoRow("Rate", text("At most "+rate+" an hour; far past it, it's paused.")),
		padded(0, 6, 0, 0, container.NewHBox()))
}

func (r *Routine) nextRunRow(e *contract.RunStatusEntry) fyne.CanvasObject {
	var next *time.Time
	if e != nil && e.NextRunAt != nil {
		next = e.NextRunAt
	} else if r.detail != nil {
		next = r.detail.Next
	}
	if next == nil {
		return infoRow("Next run", quiet("None"))
	}
	return infoRow("Next run", widget.NewLabel(when(*next, r.now())))
}

func (r *Routine) access() []fyne.CanvasObject {
	d := r.detail
	state := tag("Trusted", successColour)
	if !d.Trusted {
		state = tag("Not trusted", theme.ColorNameWarning)
	}
	title := "What it can reach"
	if d.Program != nil {
		title = "What it runs"
	}
	objects := []fyne.CanvasObject{newDisclosure(r.accessOpen, false, r.toggleAccess,
		container.NewBorder(nil, nil, nil, state, heading(title, false)))}
	if !r.accessOpen {
		return objects
	}
	objects = append(objects, divider())
	review := contract.HookView{Name: d.Name, Servers: d.Servers, Tools: d.Tools,
		BuiltinTools: d.BuiltinTools, Folder: d.Folder, Program: d.Program}
	if r.review != nil {
		review = *r.review
	}
	if review.ToolsError != "" {
		objects = append(objects, infoRow("Tools", errorRow(review.ToolsError)))
	}
	var signIn fyne.CanvasObject
	if review.Program != nil && r.can("sign-in") {
		signIn = r.signInRow()
	}
	objects = append(objects, trustReview(review, "", "", nil, r.pending.busy(), signIn)...)
	if r.trustError != "" {
		objects = append(objects, padded(0, 8, rowInset, rowInset, errorRow(r.trustError)))
	}
	return objects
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
	f := sourceFile{title: "Prompt file", description: d.Description, path: d.Path, source: d.Source,
		model: cmp.Or(d.AgentModel, d.Model, "The backend's default")}
	if d.Program != nil {
		f.title, f.folder, f.model = "Program file", d.Folder, ""
	}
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
