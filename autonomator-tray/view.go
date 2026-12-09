//go:build linux || windows

package main

import (
	"fmt"
	"log"
	"sync"

	"fyne.io/systray"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/app"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

func openLog(info app.Info) {
	c := cli.CLI{Path: info.CLI, Command: info.Command}
	p, err := c.Paths()
	if err == nil && p.FrontendLog == "" {
		err = fmt.Errorf("%s paths names no frontend log", info.Command)
	}
	if err != nil {
		log.Printf("logging here: %v", err)
		return
	}
	l, err := tray.OpenLog(p.FrontendLog, tray.LogLimit)
	if err != nil {
		log.Printf("logging here: %v", err)
		return
	}
	log.SetFlags(log.LstdFlags)
	tray.SetLog(l)
}

type view struct {
	icons  map[tray.Frame][]byte
	dots   map[string][]byte
	choose func(tray.Action)
	label  func(string) string

	mu    sync.Mutex
	shown []tray.MenuItem
	rows  []*row
}

type row struct {
	item   *systray.MenuItem
	action tray.Action
	sub    []*row
}

func (v *view) SetIcon(f tray.Frame) { systray.SetIcon(v.icons[f]) }

func (v *view) SetMenu(items []tray.MenuItem) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.rows != nil && tray.SameShape(v.shown, items) {
		v.update(v.rows, v.shown, items)
		v.shown = items
		return
	}
	systray.ResetMenu()
	v.rows = nil
	for _, it := range items {
		v.rows = append(v.rows, v.add(nil, it))
	}
	v.shown = items
}

func (v *view) update(rows []*row, was, items []tray.MenuItem) {
	for i, it := range items {
		r := rows[i]
		if r == nil {
			continue
		}
		r.action = it.Action
		if it.Text != was[i].Text {
			r.item.SetTitle(v.label(it.Text))
		}
		if it.Health != was[i].Health {
			r.item.SetIcon(v.dots[it.Health])
		}
		v.update(r.sub, was[i].Submenu, it.Submenu)
	}
}

func (v *view) add(parent *systray.MenuItem, it tray.MenuItem) *row {
	if it.Separator {
		if parent == nil {
			systray.AddSeparator()
		} else {
			parent.AddSeparator()
		}
		return nil
	}
	var m *systray.MenuItem
	if parent == nil {
		m = systray.AddMenuItem(v.label(it.Text), "")
	} else {
		m = parent.AddSubMenuItem(v.label(it.Text), "")
	}
	r := &row{item: m, action: it.Action}
	if it.Health != "" {
		m.SetIcon(v.dots[it.Health])
	}
	for _, sub := range it.Submenu {
		r.sub = append(r.sub, v.add(m, sub))
	}
	if it.Action.Kind == tray.None {
		if len(it.Submenu) == 0 {
			m.Disable()
		}
		return r
	}
	go func() {
		for range m.ClickedCh {
			v.mu.Lock()
			a := r.action
			v.mu.Unlock()
			v.choose(a)
		}
	}()
	return r
}
