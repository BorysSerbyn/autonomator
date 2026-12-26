package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type runHistory struct {
	cli    cli.CLI
	async  Async
	after  After
	name   string
	now    func() time.Time
	redraw func()
	failed func(string)

	runs         []contract.RunSummary
	err          string
	entries      map[string]contract.RunRecord
	runErrors    map[string]string
	openRuns     map[string]bool
	slowRuns     map[string]bool
	openedLatest bool
	openCalls    map[string]bool
}

func newRunHistory(c cli.CLI, async Async, name string, now func() time.Time, redraw func(), failed func(string)) *runHistory {
	return &runHistory{cli: c, async: async, after: Later, name: name, now: now, redraw: redraw, failed: failed,
		entries: map[string]contract.RunRecord{}, runErrors: map[string]string{}, openRuns: map[string]bool{}, slowRuns: map[string]bool{}, openCalls: map[string]bool{}}
}

func (h *runHistory) load() {
	h.async(func() func() {
		page, err := h.cli.Runs(h.name, cli.RunsFlags{Limit: new(RunsShown)})
		list := page.Runs
		return func() {
			if err != nil {
				h.err = err.Error()
			} else {
				h.runs, h.err = list, ""
				if !h.openedLatest && len(list) > 0 {
					h.openedLatest = true
					h.open(list[0].ID)
				}
			}
			h.redraw()
		}
	})
}

func (h *runHistory) toggle(id string) {
	if h.openRuns[id] {
		delete(h.openRuns, id)
		h.redraw()
		return
	}
	h.openRuns[id] = true
	h.redraw()
	if _, ok := h.entries[id]; ok {
		return
	}
	patiently(h.async, h.after, func() {
		h.slowRuns[id] = true
		h.redraw()
	}, func() func() {
		read := h.read(id)
		return func() {
			delete(h.slowRuns, id)
			read()
			h.redraw()
		}
	})
}

func (h *runHistory) open(id string) {
	h.openRuns[id] = true
	if _, ok := h.entries[id]; ok {
		return
	}
	h.async(func() func() {
		read := h.read(id)
		return func() {
			read()
			h.redraw()
		}
	})
}

func (h *runHistory) read(id string) func() {
	e, err := h.cli.RunsShow(id, cli.RunsShowFlags{})
	return func() {
		if err != nil {
			h.runErrors[id] = err.Error()
			return
		}
		h.entries[id] = e
		delete(h.runErrors, id)
	}
}

func (h *runHistory) openReport(id string) {
	h.async(func() func() {
		_, err := h.cli.RunsShow(id, cli.RunsShowFlags{Open: true})
		return func() {
			if err != nil {
				h.failed(err.Error())
			}
		}
	})
}

func (h *runHistory) view() fyne.CanvasObject {
	count := fyne.CanvasObject(container.NewHBox())
	if len(h.runs) > 0 {
		count = quiet(plural(len(h.runs), "run", "runs"))
	}
	objects := []fyne.CanvasObject{cardTitle("Runs", count)}
	switch {
	case h.err != "":
		objects = append(objects, padded(0, 10, rowInset, rowInset, errorRow(h.err)))
	case len(h.runs) == 0:
		objects = append(objects, divider(), padded(20, 20, 0, 0, container.NewCenter(quiet("It hasn't run yet."))))
	}
	for _, run := range h.runs {
		objects = append(objects, divider(), h.row(run))
		if !h.openRuns[run.ID] {
			continue
		}
		if detail := h.detail(run.ID); detail != nil {
			objects = append(objects, padded(0, 14, 34, rowInset, detail))
		}
	}
	return card(false, objects...)
}

func (h *runHistory) row(run contract.RunSummary) fyne.CanvasObject {
	line := container.NewHBox(widget.NewLabelWithStyle(when(run.StartedAt, h.now()), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		outcomeTag(run.Outcome, run.Health))
	if run.Origin != "" {
		line.Add(tag(run.Origin, ""))
	}
	if run.Dismissed {
		line.Add(tag("dismissed", ""))
	}
	left := container.NewVBox(line)
	if run.Reason != "" {
		reason := quiet(run.Reason)
		if !h.openRuns[run.ID] {
			reason.Truncation = fyne.TextTruncateEllipsis
		} else {
			reason.Wrapping = fyne.TextWrapWord
		}
		left.Add(reason)
	}
	numbers := container.NewVBox()
	if run.ToolCalls > 0 {
		numbers.Add(quiet(plural(run.ToolCalls, "tool call", "tool calls")))
	}
	if run.CostUSD > 0 {
		numbers.Add(quiet(cost(run.CostUSD)))
	}
	id := run.ID
	row := newDisclosure(h.openRuns[id], false, func() { h.toggle(id) }, container.NewBorder(nil, nil, nil, numbers, left))
	row.copies = []copyItem{{"Copy Reason", run.Reason}}
	return row
}

func (h *runHistory) detail(id string) fyne.CanvasObject {
	if h.slowRuns[id] {
		return spinner()
	}
	if msg, ok := h.runErrors[id]; ok {
		return errorRow(msg)
	}
	e, ok := h.entries[id]
	if !ok {
		return nil
	}
	box := container.NewVBox()
	if len(e.Events) > 0 {
		box.Add(events(e.Events, h.now()))
	}
	if e.Extra != "" {
		extra := quiet(e.Extra)
		extra.Wrapping = fyne.TextWrapWord
		extra.Selectable = true
		box.Add(container.NewVBox(heading("Run by hand with", false), extra))
	}
	report := widget.NewButton("Open Report", func() { h.openReport(id) })
	if res := e.Result; res != nil {
		tags := container.NewHBox()
		if res.Outcome != "" {
			tags.Add(tag(res.Outcome, ""))
		}
		if res.DryRun {
			tags.Add(tag("dry run", theme.ColorNamePrimary))
		}
		if len(tags.Objects) > 0 {
			box.Add(tags)
		}
		if res.Case != "" {
			box.Add(text("Nothing to do: " + res.Case))
		}
		if res.Evidence != "" {
			evidence := quiet(res.Evidence)
			evidence.Wrapping = fyne.TextWrapWord
			evidence.Selectable = true
			box.Add(evidence)
		}
		if res.Text != "" {
			out := text(res.Text)
			out.Selectable = true
			box.Add(card(true, withCopy(padded(4, 4, 6, 6, out), res.Text)))
		}
		box.Add(toolCalls(res, h.openCalls[id], func() {
			h.openCalls[id] = !h.openCalls[id]
			h.redraw()
		}))
		tokens := fmt.Sprintf("%d in · %d out · %d cached · %s", res.InputTokens, res.OutputTokens, res.CachedTokens, res.Backend)
		box.Add(container.NewBorder(nil, nil, quiet(tokens), report))
	} else {
		if t := e.Reason; t != "" {
			l := text(t)
			l.Selectable = true
			box.Add(withCopy(l, t))
		}
		if p := e.Program; p != nil {
			box.Add(programRun(*p, e.FinishedAt, h.now()))
		}
		box.Add(right(report))
	}
	return box
}

func events(list []contract.Event, now time.Time) fyne.CanvasObject {
	title := "For this event"
	if len(list) > 1 {
		title = "For these " + itoa(len(list)) + " events"
	}
	var rows []fyne.CanvasObject
	for i, e := range list {
		if i > 0 {
			rows = append(rows, divider())
		}
		about := []string{when(e.At, now)}
		if e.Stream != "" {
			about = append(about, "from "+e.Stream)
		}
		about = append(about, e.ID)
		head := container.NewBorder(nil, nil, widget.NewLabelWithStyle(e.Type, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true}), nil,
			secondary(strings.Join(about, " · ")))
		row := container.NewVBox(head)
		if data := cli.DataText(e); data != "" {
			d := mono(data)
			d.SizeName = captionSize
			row.Add(withCopy(padded(-8, 0, 0, 0, d), data))
		}
		rows = append(rows, padded(2, 2, 6, 6, row))
	}
	return container.NewVBox(quiet(title), card(true, rows...))
}

type memoryList struct {
	cli    cli.CLI
	async  Async
	name   string
	text   func() string
	redraw func()

	memories []contract.Memory
	loaded   bool
	err      string
	draft    string
}

func newMemoryList(c cli.CLI, async Async, name string, text func() string, redraw func()) *memoryList {
	return &memoryList{cli: c, async: async, name: name, text: text, redraw: redraw}
}

func (m *memoryList) load() {
	m.async(func() func() {
		list, err := m.cli.MemoryList(cli.MemoryListFlags{Routine: m.name})
		return func() {
			if err != nil {
				m.err = err.Error()
			} else {
				m.memories = list
			}
			m.loaded = true
			m.redraw()
		}
	})
}

func (m *memoryList) add(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	m.async(func() func() {
		_, err := m.cli.MemoryAdd(text, cli.MemoryAddFlags{Routine: m.name})
		return func() {
			if err != nil {
				m.err = err.Error()
			} else {
				m.err, m.draft = "", ""
			}
			m.load()
		}
	})
}

func (m *memoryList) remove(id string) {
	m.async(func() func() {
		err := m.cli.MemoryRm(id)
		return func() {
			m.err = ""
			if err != nil {
				m.err = err.Error()
			}
			m.load()
		}
	})
}

func (m *memoryList) view() fyne.CanvasObject {
	count := fyne.CanvasObject(container.NewHBox())
	if len(m.memories) > 0 {
		count = quiet(plural(len(m.memories), "memory", "memories"))
	}
	objects := []fyne.CanvasObject{cardTitle("Memories", count),
		padded(0, 6, rowInset-8, rowInset, secondary(m.text()))}
	if m.loaded && len(m.memories) == 0 {
		objects = append(objects, divider(), padded(16, 16, 0, 0, container.NewCenter(quiet("No memories yet."))))
	}
	for _, mem := range m.memories {
		id := mem.ID
		remove := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() { m.remove(id) })
		remove.Importance = widget.LowImportance
		t := text(mem.Text)
		t.Selectable = true
		objects = append(objects, divider(), padded(2, 2, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, container.NewCenter(remove), t)))
	}
	field := widget.NewEntry()
	field.SetPlaceHolder("Something " + m.name + " should remember")
	field.SetText(m.draft)
	field.OnChanged = func(s string) { m.draft = s }
	field.OnSubmitted = m.add
	add := widget.NewButton("Add", func() { m.add(field.Text) })
	objects = append(objects, divider(), padded(8, 8, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, add, field)))
	if m.err != "" {
		objects = append(objects, padded(0, 10, rowInset, rowInset, errorRow(m.err)))
	}
	return card(false, objects...)
}
