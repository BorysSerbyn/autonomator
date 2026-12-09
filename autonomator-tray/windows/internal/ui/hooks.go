package ui

import (
	"reflect"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

type Hooks struct {
	cli         cli.CLI
	async       Async
	openHook    func(name string)
	turnOn      func(name string)
	turning     *listTurnOn
	openWatcher func(name string)
	now         func() time.Time

	hooks         []cli.HookInfo
	watchers      []cli.WatcherInfo
	status        *cli.RunStatus
	loadError     string
	watchersError string
	loaded        bool
	generation    int

	scroll *container.Scroll
}

func hookTrusted(hk cli.HookInfo, watcher *cli.WatcherInfo) bool {
	return hk.Trusted && watcher != nil && watcher.Trusted
}

func NewHooks(c cli.CLI, async Async, openHook, turnOn, openWatcher func(string)) *Hooks {
	h := &Hooks{cli: c, async: async, openHook: openHook, turnOn: turnOn, openWatcher: openWatcher, now: time.Now}
	h.turning = &listTurnOn{async: async, redraw: h.refresh, turnedOn: h.Load}
	h.scroll = container.NewVScroll(container.NewVBox())
	h.refresh()
	return h
}

func (h *Hooks) Content() fyne.CanvasObject { return h.scroll }

func (h *Hooks) Load() {
	h.generation++
	mine := h.generation
	h.async(func() func() {
		hooks, err := h.cli.Hooks()
		watchers, werr := h.cli.Watchers()
		return func() {
			if mine != h.generation {
				return
			}
			h.loadError, h.watchersError = "", ""
			if err != nil {
				h.loadError = err.Error()
			} else {
				h.hooks = hooks
			}
			if werr != nil {
				h.watchersError = werr.Error()
			} else {
				h.watchers = watchers
			}
			h.loaded = true
			h.turning.loaded()
			h.refresh()
		}
	})
}

func (h *Hooks) Update(s *cli.RunStatus) {
	changed := !reflect.DeepEqual(hooksShape(h.status), hooksShape(s)) || rowsChanged(h.status, s)
	shown := shownChanged(h.status, s, h.now())
	h.status = s
	if shown {
		h.refresh()
	}
	if changed {
		h.Load()
	}
}

func hooksShape(s *cli.RunStatus) [][4]string {
	if s == nil {
		return nil
	}
	var out [][4]string
	for _, hk := range s.Hooks {
		outcome := ""
		if hk.LastRun != nil {
			outcome = hk.LastRun.Outcome
		}
		on := "off"
		if hk.Enabled {
			on = "on"
		}
		out = append(out, [4]string{hk.Name, outcome, on, hk.Problem})
	}
	return out
}

func (h *Hooks) refresh() {
	setContent(h.scroll, padded(16, 16, 16, 16, h.render()))
}

func (h *Hooks) render() fyne.CanvasObject {
	box := container.NewVBox(lines(pageTitle("Hooks"),
		secondary("Prompts and programs run when something happens, instead of on a schedule.")))
	box.Objects = append(box.Objects, h.turning.errors()...)
	if !responding(h.status, h.now()) {
		box.Add(banner("Not responding", "The scheduler isn't updating its status, so what's shown may be out of date."))
	}
	switch {
	case h.loadError != "":
		box.Add(banner("Couldn't read the hooks", h.loadError))
	case !h.loaded:
		box.Add(spinner())
	default:
		origin := func(hk cli.HookInfo) (string, string) { return hk.Remote, hk.RemoteState }
		for _, o := range grouped(h.hooks, origin, h.status, h.now(), "No hooks.", h.hookRow, listDivider) {
			box.Add(o)
		}
	}
	box.Add(padded(8, 0, 0, 0, heading("Watchers", false)))
	switch {
	case h.watchersError != "":
		box.Add(banner("Couldn't read the watchers", h.watchersError))
	case h.loaded:
		origin := func(w cli.WatcherInfo) (string, string) { return w.Remote, w.RemoteState }
		for _, o := range grouped(h.watchers, origin, h.status, h.now(), "No watchers.", h.watcherRow, divider) {
			box.Add(o)
		}
	}
	box.Add(rich("Add a hook or a watcher from a terminal: `" + h.cli.Command + " guide hooks` says how."))
	return box
}

func (h *Hooks) hookRow(hk cli.HookInfo) fyne.CanvasObject {
	st := h.status.Hook(hk.Name)
	health, summary, running := standing(st, hk.Health, hk.Summary, hk.Running)
	last := hk.LastRun
	if st != nil {
		if st.LastRun != nil {
			last = st.LastRun
		}
	}
	kind := "Prompt"
	if hk.IsProgram() {
		kind = "Program"
	}
	name := container.NewHBox(rowTitle(hk.Name), tag(kind, ""))
	body := lines(name, secondary(onText(hk.On)))
	reason := ""
	if last != nil {
		body.Add(lastRunLine(last, h.now()))
		reason = last.Reason
	}
	n := hk.Name
	var watcher *cli.WatcherInfo
	for i := range h.watchers {
		if h.watchers[i].Name == hk.On.Watcher {
			watcher = &h.watchers[i]
		}
	}
	on := h.turning.button(n, hk.Can("turn-on"), hookTrusted(hk, watcher), func() { h.turnOn(n) }, func() error { return h.cli.TrustHook(n, true) })
	return listRow(health, running, padded(4, 4, 0, 0, body), summary, reason, on, func() { h.openHook(n) })
}

func (h *Hooks) watcherRow(w cli.WatcherInfo) fyne.CanvasObject {
	name := container.NewHBox(rowTitle(w.Name))
	for _, t := range watcherTags(w) {
		name.Add(t)
	}
	heard := "No hook listens"
	if len(w.Hooks) > 0 {
		heard = "Heard by " + strings.Join(w.Hooks, ", ")
	}
	body := lines(name, secondary(modeText(w)), secondary(heard))
	if w.Error != "" {
		why := w.Error
		if w.ErrorAt != nil {
			why += " (since " + when(*w.ErrorAt, h.now()) + ")"
		}
		l := text(why)
		l.Importance = widget.DangerImportance
		body.Add(l)
	}
	n := w.Name
	row := newLinkRow(func() { h.openWatcher(n) }, padded(4, 4, 0, 0, body))
	row.copies = []copyItem{{"Copy Error", w.Error}}
	return row
}
