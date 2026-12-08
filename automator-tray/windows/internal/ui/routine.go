package ui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/automator-tray/internal/cli"
)

// The tabs of a routine's window.
const (
	OverviewTab = "Overview"
	RunsTab     = "Runs"
	MemoriesTab = "Memories"
	SettingsTab = "Settings"
)

var routineTabs = []string{OverviewTab, RunsTab, MemoriesTab, SettingsTab}

// RunsShown is how many of a routine's latest runs its window lists.
const RunsShown = 50

// Routine is a routine's window's content: the routine (`routines show`),
// its entry in run status, its controls (run now or a dry run, stop, pause
// or resume, delete), its trust review, runs, memories and settings, all
// as the core gives them. Every change goes through the CLI, then what
// changed is read again. It mirrors automator-ui's RoutineModel and
// RoutineDetailView.
type Routine struct {
	cli   cli.CLI
	win   fyne.Window
	async Async
	name  string
	now   func() time.Time
	// confirm asks before something that can't be undone (a dialog).
	confirm func(title, message, action string, yes func())
	// deleted is called once the routine is deleted (its window closes).
	deleted func()

	tab       string
	detail    *cli.RoutineDetail
	loadError string
	status    *cli.RunStatus

	settings []cli.Setting
	errors   map[string]string

	history  *runHistory
	memories *memoryList

	review     *cli.TrustOutput
	trustError string
	accessOpen bool

	// turnOn is its one review and confirm; reviewWhenLoaded opens it once
	// the routine is read, if it needs turning on (from the menu, a reason).
	turnOn           *turnOn
	reviewWhenLoaded bool
	// resolve is Resolve Missed Occurrences…; resolveWhenLoaded opens it
	// once it's read (from its yellow reason, a catch-up's notification).
	resolve           *resolve
	resolveWhenLoaded bool
	// granter is Grant… for the permissions it needs; watchingPermissions,
	// whether it's read again while one isn't allowed.
	granter             *granter
	watchingPermissions bool

	// signingIn is a program's sign-in to its secrets, waiting for me.
	signingIn   bool
	signInError string

	// actionError is why the last control failed; pending, the control
	// waiting for the core, or for its state to show.
	actionError string
	pending     *pendingAction

	// bugs is Export Logs… and Report a Bug….
	bugs *bugReporter

	scroll *container.Scroll
}

// NewRoutine makes a routine's window's content; Load reads it, Update gives
// it run status.
func NewRoutine(c cli.CLI, win fyne.Window, async Async, name string, deleted func()) *Routine {
	r := &Routine{cli: c, win: win, async: async, name: name, now: time.Now, deleted: deleted, tab: OverviewTab,
		errors: map[string]string{}}
	r.history = newRunHistory(c, async, name, func() time.Time { return r.now() }, r.refresh,
		func(msg string) { r.actionError = msg; r.refresh() })
	r.memories = newMemoryList(c, async, name, r.refresh)
	r.turnOn = newTurnOn(c, async, name, false, r.summary, r.refresh, r.Load)
	r.pending = newPendingAction(async, r.refresh)
	r.granter = newGranter(c, async, r.refresh, r.loadDetail)
	r.bugs = newBugReporter(c, win, async, name, false, r.refresh, func(msg string) { r.actionError = msg; r.refresh() })
	r.confirm = confirmDialog(win)
	r.resolve = newResolve(c, win, async, name, false, r.can, r.Load)
	r.scroll = container.NewVScroll(container.NewVBox())
	r.refresh()
	return r
}

// Content is what the window shows.
func (r *Routine) Content() fyne.CanvasObject { return r.scroll }

// entry is the routine's entry in run status.
func (r *Routine) entry() *cli.RoutineStatus { return r.status.Routine(r.name) }

func (r *Routine) lastRun() *cli.LastRun {
	if e := r.entry(); e != nil && e.LastRun != nil {
		return e.LastRun
	}
	if r.detail != nil {
		return r.detail.LastRun
	}
	return nil
}

// running is whether a run is going or waiting its turn: Stop replaces Run Now.
func (r *Routine) running() bool { return r.lastRun().InProgress() }

func (r *Routine) can(action string) bool { return r.detail != nil && r.detail.Can(action) }

// Load reads everything again (its memories once it's known to be an LLM
// routine: a program has none).
func (r *Routine) Load() {
	r.read(r.loadSettings)
	r.history.load()
}

// isProgram is whether it's a program, not an LLM routine.
func (r *Routine) isProgram() bool { return r.detail != nil && r.detail.IsProgram() }

// tabs are the tabs it has: a program has no memories.
func (r *Routine) tabs() []string {
	if !r.isProgram() {
		return routineTabs
	}
	return []string{OverviewTab, RunsTab, SettingsTab}
}

// Update shows a new run status; when the routine's last run changed, its
// runs and detail are read again.
func (r *Routine) Update(s *cli.RunStatus) {
	var before, after cli.RoutineStatus
	if e := r.entry(); e != nil {
		before = *e
	}
	rows := rowsChanged(r.status, s)
	r.status = s
	if e := r.entry(); e != nil {
		after = *e
	}
	r.pending.settle()
	r.refresh()
	if !sameRun(before.LastRun, after.LastRun) || before.Problem != after.Problem || rows || occurrencesChanged(before, after) {
		r.loadDetail()
		r.history.load()
		r.turnOn.statusChanged()
	}
}

func sameRun(a, b *cli.LastRun) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.Outcome == b.Outcome
}

// ShowTab shows one of the window's tabs.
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
				r.detail, r.loadError = &d, ""
				r.pending.settle()
				r.granter.saw(d.Permissions)
				r.watchPermissions()
				if d.Can("edit") {
					if local != nil {
						local()
					}
					if !d.IsProgram() && !r.memories.loaded {
						r.memories.load()
					}
				}
				if r.reviewWhenLoaded {
					r.reviewWhenLoaded = false
					if d.Can("turn-on") {
						r.turnOn.start()
					}
				}
				if r.resolveWhenLoaded {
					r.resolveWhenLoaded = false
					if r.resolve.offered() {
						r.resolve.open()
					}
				}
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

// The runs

// ShowRun shows one of its runs (a notification's): the Runs tab, with it open.
func (r *Routine) ShowRun(id string) { r.showRun(id) }

// showRun shows one run: the Runs tab, with it open.
func (r *Routine) showRun(id string) {
	r.tab = RunsTab
	r.history.open(id)
	r.refresh()
}

// The controls

// control runs a control's command (`action`, its button saying `label`
// meanwhile), then `then`; it stays pending until `until` shows in its
// state (nil: until the command returns). Its failure shows as before.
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

// runNow is Run Now ("Starting…" until run status says it runs, or a run
// that started has ended already), or Dry Run (until it's started: run
// status doesn't follow a dry run).
func (r *Routine) runNow(dryRun bool) {
	var before *time.Time
	if e := r.entry(); e != nil && e.LastRun != nil {
		before = e.LastRun.StartedAt
	}
	started := func() bool {
		e := r.entry()
		return r.running() || (e != nil && e.LastRun != nil && !sameTime(e.LastRun.StartedAt, before))
	}
	if dryRun {
		r.control("dry-run", "Starting dry run…", nil, func() error { return r.cli.StartRun(r.name, true) }, nil)
		return
	}
	r.control("run", "Starting…", started, func() error { return r.cli.StartRun(r.name, false) }, nil)
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// stop is Stop: "Stopping…" until it no longer runs.
func (r *Routine) stop() {
	r.control("stop", "Stopping…", func() bool { return !r.running() }, func() error { return r.cli.StopRun(r.name) }, nil)
}

func (r *Routine) setPaused(paused bool) {
	action, label := "resume", "Resuming…"
	if paused {
		action, label = "pause", "Pausing…"
	}
	r.control(action, label, func() bool { return r.detail != nil && r.detail.Enabled != paused },
		func() error { return r.cli.SetPaused(r.name, paused) }, r.Load)
}

func (r *Routine) askDelete() {
	what := "Its file, settings, trust and memories are deleted. Its run history is kept."
	if r.isProgram() {
		what = "Its copy, settings, trust and secrets are deleted. Its run history and data folder are kept."
	}
	r.confirm("Delete "+r.name+"?", what, "Delete", func() {
		r.control("delete", "Deleting…", nil, func() error { return r.cli.DeleteRoutine(r.name) }, r.deleted)
	})
}

// Settings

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

// Memories

// Trust

func (r *Routine) toggleAccess() {
	r.accessOpen = !r.accessOpen
	if r.accessOpen && r.review == nil && r.can("turn-on") {
		r.loadTrust()
	}
	r.refresh()
}

func (r *Routine) loadTrust() {
	r.async(func() func() {
		review, err := r.cli.TrustCheck(r.name)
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

// signIn signs in to a program's secrets (`auth login <program>
// --browser`): the core opens a page in the browser to enter them, as
// setup's sign-in step does. Then what's stored is read again.
func (r *Routine) signIn() {
	r.signingIn = true
	r.refresh()
	r.async(func() func() {
		err := r.cli.SignIn(r.name, "program")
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

// signInRow is Sign In… under a program's secrets while one isn't stored
// (or the wait for it, and why it failed); nil when none is missing.
func (r *Routine) signInRow(p *cli.ProgramInfo) fyne.CanvasObject {
	return signInRow(p, r.signingIn, r.signInError, r.signIn)
}

// signInRow is Sign In… under an executable's secrets (a program's, a
// hook's, a watcher's) while one isn't stored, or the wait for it
// (signingIn), and why it failed; nil when none is missing.
func signInRow(p *cli.ProgramInfo, signingIn bool, problem string, start func()) fyne.CanvasObject {
	if !needsSignIn(p) && problem == "" {
		return nil
	}
	box := container.NewVBox()
	switch {
	case signingIn:
		box.Add(container.NewHBox(spinner(), quiet("Enter them on the page in your browser…")))
	case needsSignIn(p):
		box.Add(container.NewHBox(widget.NewButton("Sign In…", start), quiet("Opens your browser to enter them.")))
	}
	if problem != "" {
		box.Add(errorRow(problem))
	}
	return box
}

// Resolve opens Resolve Missed Occurrences…, once it's read, if it has any
// (the window opened, or raised, from its yellow reason or a catch-up's
// notification).
func (r *Routine) Resolve() {
	if r.detail == nil {
		r.resolveWhenLoaded = true
		return
	}
	if r.resolve.offered() {
		r.resolve.open()
	}
}

// occurrences are its gaps and its catch-up under way, as run status has
// them, else as its row does.
func (r *Routine) occurrences() (int, *cli.CatchingUp) {
	var o cli.Occurrences
	if r.detail != nil {
		o = r.detail.Occurrences
	}
	return occurrencesNow(r.entry(), o)
}

// stopCatchUp stops its catch-up: "Stopping…" until it's no longer under way.
func (r *Routine) stopCatchUp() {
	r.control("stop", "Stopping…", func() bool { _, c := r.occurrences(); return c == nil },
		func() error { return r.cli.StopRun(r.name) }, nil)
}

// occurrencesView is what's under its header about missed occurrences:
// why it's yellow, and its catch-up under way.
func (r *Routine) occurrencesView(box *fyne.Container) {
	gaps, catchingUp := r.occurrences()
	if n := r.resolve.note(gaps); n != nil {
		box.Add(n)
	}
	if catchingUp != nil {
		stop := offer(widget.NewButtonWithIcon(r.pending.title("Stop", "stop"), theme.MediaStopIcon(), r.stopCatchUp), r.can("stop"))
		if r.pending.busy() {
			stop.Disable()
		}
		box.Add(catchingUpView(*catchingUp, stop))
	}
}

// Review opens its Turn On review, once it's read, if it needs turning on
// (the window opened, or raised, from the menu or a reason).
func (r *Routine) Review() {
	if r.detail == nil {
		r.reviewWhenLoaded = true
		return
	}
	if r.detail.Can("turn-on") {
		r.turnOn.start()
	}
}

// watchPermissions reads it again now and then while a permission it needs
// isn't allowed (the scheduler records it within a pass).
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

// summary is what it does, in a line, for its review.
func (r *Routine) summary() string {
	d := r.detail
	if d == nil {
		return ""
	}
	var parts []string
	if d.Description != "" {
		parts = append(parts, d.Description)
	}
	if d.ScheduleText != "" {
		parts = append(parts, "Runs: "+d.ScheduleText+".")
	}
	return strings.Join(parts, " ")
}

// The view

func (r *Routine) refresh() {
	setContent(r.scroll, padded(16, 16, 16, 16, r.render()))
}

func (r *Routine) render() fyne.CanvasObject {
	box := container.NewVBox(r.header())
	r.occurrencesView(box)
	if d := r.detail; d != nil && d.Program != nil && !r.running() {
		// What Dry Run does with a program depends on whether it writes.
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
	if r.turnOn.showing {
		box.Add(r.turnOn.view())
	}
	if d := r.detail; d != nil && !r.turnOn.showing {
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
	if d := r.detail; d != nil {
		health, summary = d.Health, d.Summary
	}
	health, summary = standing(r.entry(), health, summary)
	title := lines(pageTitle(r.name))
	if summary != "" {
		title.Add(headerSummary(summary, health == "error"))
	}
	if d := r.detail; d != nil && d.Remote != "" {
		title.Add(remoteNote(d.Remote))
	}
	dot := padded(0, 0, 0, 2, healthDot(health, 12))
	if r.resolve.offered() {
		// Resolve Missed Occurrences… makes the controls too wide to share
		// the title's line: they go under it, the title keeping its width.
		return container.NewVBox(container.NewBorder(nil, nil, dot, nil, title), right(r.controls()))
	}
	return container.NewBorder(nil, nil, dot, container.NewCenter(r.controls()), title)
}

func (r *Routine) controls() fyne.CanvasObject {
	var buttons []*widget.Button
	if r.running() {
		stop := offer(widget.NewButtonWithIcon(r.pending.title("Stop", "stop"), theme.MediaStopIcon(), r.stop), r.can("stop"))
		stop.Importance = widget.DangerImportance
		buttons = append(buttons, stop)
	} else {
		run := offer(widget.NewButtonWithIcon(r.pending.title("Run Now", "run"), theme.MediaPlayIcon(), func() { r.runNow(false) }), r.can("run"))
		buttons = append(buttons, run, offer(widget.NewButton(r.pending.title("Dry Run", "dry-run"), func() { r.runNow(true) }), r.can("dry-run")))
	}
	if r.resolve.offered() {
		buttons = append(buttons, r.resolve.button())
	}
	if d := r.detail; d != nil {
		buttons = append(buttons, toggle(r.can, r.pending, r.turnOn.start, r.setPaused))
	}
	buttons = append(buttons, offer(widget.NewButtonWithIcon("Delete…", theme.DeleteIcon(), r.askDelete), r.can("delete")))
	return buttonRow(buttons, r.pending.busy())
}

// Overview: the status, what it can reach, and Export Logs… and Report a Bug….

func (r *Routine) overview() fyne.CanvasObject {
	box := container.NewVBox(card(false, r.statusRows()...))
	if r.detail != nil {
		box.Add(card(false, r.access()...))
		if c := r.granter.card(r.detail.Permissions); c != nil {
			box.Add(c)
		}
	}
	box.Add(r.bugs.view(r.can))
	return box
}

func (r *Routine) statusRows() []fyne.CanvasObject {
	e := r.entry()
	rows := []fyne.CanvasObject{cardTitle("Status"), divider()}
	if e != nil && e.Problem != "" {
		rows = append(rows, infoRow("Can't schedule", errorRow(e.Problem)))
	}
	last := r.lastRun()
	if last == nil {
		rows = append(rows, infoRow("Last run", quiet("Never")))
	} else {
		at := "Waiting for its turn"
		if last.StartedAt != nil {
			at = when(*last.StartedAt, r.now())
		}
		line := container.NewHBox(widget.NewLabel(at), outcomeTag(last.Outcome))
		if last.Trigger != "" {
			line.Add(tag(last.Trigger, ""))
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
	var next *time.Time
	if e != nil && e.NextRunAt != nil {
		next = e.NextRunAt
	} else if r.detail != nil {
		next = r.detail.Next
	}
	if next != nil {
		rows = append(rows, infoRow("Next run", widget.NewLabel(when(*next, r.now()))))
	} else {
		rows = append(rows, infoRow("Next run", quiet("None")))
	}
	if d := r.detail; d != nil {
		gaps, _ := r.occurrences()
		rows = append(rows, eachRunRows(d.Occurrences, gaps)...)
	}
	return append(rows, padded(0, 6, 0, 0, container.NewHBox()))
}

// access is what the routine can reach (a program's: what it runs), read
// only, opening to its review.
func (r *Routine) access() []fyne.CanvasObject {
	d := r.detail
	state := tag("Trusted", successColour)
	if !d.Trusted {
		state = tag("Not trusted", theme.ColorNameWarning)
	}
	title := "What it can reach"
	if d.IsProgram() {
		title = "What it runs"
	}
	objects := []fyne.CanvasObject{newDisclosure(r.accessOpen, false, r.toggleAccess,
		container.NewBorder(nil, nil, nil, state, heading(title, false)))}
	if !r.accessOpen {
		return objects
	}
	objects = append(objects, divider())
	review := cli.TrustOutput{Routine: d.Name, Surface: cli.Surface{Servers: d.Servers, Tools: d.Tools,
		BuiltinTools: d.BuiltinTools, Folder: d.Folder}, Program: d.Program}
	if r.review != nil {
		review = *r.review
	}
	var signIn fyne.CanvasObject
	if review.Program != nil && r.can("sign-in") {
		signIn = r.signInRow(review.Program)
	}
	// Read only: Turn On… is where it's trusted.
	objects = append(objects, trustReview(review, "", "", nil, r.pending.busy(), signIn)...)
	if r.trustError != "" {
		objects = append(objects, padded(0, 8, rowInset, rowInset, errorRow(r.trustError)))
	}
	return objects
}

// Runs: newest first, each opening to what it did.

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// toolCalls are every call the run made, in order (older records: only its
// writes), folded under their heading until open: each with its arguments
// and what it returned or its error; writes are tinted.
func toolCalls(res *cli.RunResult, open bool, toggle func()) fyne.CanvasObject {
	calls := res.Calls
	if len(calls) == 0 {
		for _, w := range res.Writes {
			calls = append(calls, cli.ToolCall{Tool: w.Tool, Args: w.Args, Write: true, Error: w.Error})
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
			// What the tool returned is outside data: shown as it came.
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

// clippedText says what of a call's result the record kept, when it was
// clipped (automator-ui's words).
func clippedText(c cli.ToolCall) string {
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

// arguments are a call's arguments by name: text as is, anything else as JSON.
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

// Memories: what its runs are given to remember; added and removed here.

// Settings: its own settings, as the Settings window's rows, and its file
// (a program's: its description file, read-only).

func (r *Routine) settingsView() fyne.CanvasObject {
	objects := []fyne.CanvasObject{cardTitle("Settings")}
	for _, e := range routineEntries(r.settings) {
		key := e.setting.Key
		objects = append(objects, divider(), settingRow(r.win, e.setting, e.label, r.errors[key], false,
			func(v string) { r.set(key, v) }, func() { r.reset(key) }))
	}
	box := container.NewVBox(card(false, objects...))
	if d := r.detail; d != nil {
		if d.IsProgram() {
			box.Add(programFile(*d, r.cli.Command))
			return box
		}
		model := firstNonEmpty(d.AgentModel, d.Model)
		var modelLabel fyne.CanvasObject = widget.NewLabel(model)
		if model == "" {
			modelLabel = quiet("The backend's default")
		}
		box.Add(card(false, cardTitle("Routine file"), divider(), infoRow("Model", modelLabel), infoRow("File", mono(d.Path)),
			padded(0, 6, 0, 0, container.NewHBox())))
	}
	return box
}

// routineEntries are a routine's settings with their labels: the key
// without "routines.<name>." (keyTree puts them two groups deep).
func routineEntries(settings []cli.Setting) []entry {
	var out []entry
	for _, g := range keyTree(settings) {
		out = append(out, g.entries...)
		for _, sub := range g.groups {
			out = append(out, sub.entries...)
		}
	}
	return out
}
