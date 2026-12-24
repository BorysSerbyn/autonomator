package main

import (
	"fmt"
	"slices"
	"time"
)

const (
	settling   = time.Minute
	idleWindow = 3 * time.Minute
	kilobyte   = 1e3
	megabyte   = 1e6
	idling     = "idle"
)

func measureCost(t *timeline) ([]figure, error) {
	fmt.Printf("Settling for %s, then idle for %s, then the load, then files changing\n", settling, idleWindow)
	if err := t.part("settling", settling, nil); err != nil {
		return nil, err
	}
	if err := each(t.daemons, (*daemon).healthy); err != nil {
		return nil, err
	}
	if err := t.part(idling, idleWindow, nil); err != nil {
		return nil, err
	}
	if err := t.load(); err != nil {
		return nil, err
	}
	if err := t.changeFiles(); err != nil {
		return nil, err
	}
	cpu := func(name string, m margin, first, last string) figure {
		return figure{name + " cpu", "CPU seconds", m, func(d *daemon) float64 { return t.window(d, first, last).cpuSeconds() }}
	}
	peak := func(name string, first, last string) figure {
		return figure{name + " memory", "MB, peak", margin{0.2, 5}, func(d *daemon) float64 { return slices.Max(t.window(d, first, last).memory()) }}
	}
	idle := func(d *daemon) window { return t.window(d, idling, idling) }
	drop := func(d *daemon) window { return t.window(d, droppingFiles, droppingFiles) }
	return []figure{
		{"boot, to the first status", "ms, fastest", margin{0.25, 30}, func(d *daemon) float64 { return slices.Min(d.eachBoot(func(b boot) float64 { return b.milliseconds })) }},
		{"boot cpu", "CPU seconds, median", margin{0.25, 0.05}, func(d *daemon) float64 { return median(d.eachBoot(func(b boot) float64 { return b.cpuSeconds })) }},
		{"idle cpu", "% of a core", margin{0.25, 0.03}, func(d *daemon) float64 { return idle(d).cpuSeconds() / idle(d).took.Seconds() * 100 }},
		{"idle memory", "MB, median", margin{0.2, 5}, func(d *daemon) float64 { return median(idle(d).memory()) }},
		{"idle disk written", "MB an hour", margin{0.5, 1}, func(d *daemon) float64 { return idle(d).written() / idle(d).took.Hours() }},
		cpu("things added", margin{0.25, 0.2}, addingThings, addingThings),
		cpu("load", margin{0.2, 1}, underLoad, underLoad),
		cpu("load, app open,", margin{0.2, 1}, withTheAppOpen, draining),
		peak("load", underLoad, draining),
		{"load disk written", "MB", margin{0.25, 1}, func(d *daemon) float64 { return t.window(d, underLoad, underLoad).written() }},
		{"load disk kept", "MB more", margin{0.25, 0.5}, func(d *daemon) float64 {
			w := t.window(d, underLoad, draining)
			return float64(w.keptAfter-w.keptBefore) / megabyte
		}},
		loadRunsMissed,
		cpu("file edited", margin{0.25, 0.05}, editingAFile, editingAFile),
		cpu("files dropped", margin{0.25, 0.05}, droppingFiles, droppingFiles),
		cpu("folder gone and back", margin{0.25, 0.05}, folderGone, folderBack),
		cpu("config edited", margin{0.25, 0.05}, configAddedTo, configPutBack),
		peak("files changing", editingAFile, configPutBack),
		{"files dropped, updates shown", "a watcher's", margin{0.5, 1}, func(d *daemon) float64 { return drop(d).updates() }},
		{"files dropped, updates' size", "MB, a watcher's", margin{0.5, 0.2}, func(d *daemon) float64 { return drop(d).updatesSize() }},
		t.filesMissed(),
	}, nil
}
