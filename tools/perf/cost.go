package main

import (
	"fmt"
	"slices"
	"time"
)

const (
	settling   = time.Minute
	idleWindow = 3 * time.Minute
	idling     = "idle"
	kilobyte   = 1e3
	megabyte   = 1e6
)

func measureCost(daemons []*daemon) ([]figure, error) {
	fmt.Printf("%d timed boots of each, then settling for %s, then idle for %s, then the load, then files changing\n", timedBoots, settling, idleWindow)
	if err := timeBoots(daemons); err != nil {
		return nil, err
	}
	m := newMeasurement(daemons)
	if err := m.settle(settling); err != nil {
		return nil, err
	}
	if err := m.part(idling, idleWindow, nil); err != nil {
		return nil, err
	}
	if err := m.load(); err != nil {
		return nil, err
	}
	steps := []step{editAFile, dropFiles, takeFolder, bringFolder, addToConfig, putConfigBack}
	if err := m.changeFiles(steps); err != nil {
		return nil, err
	}
	m.end()
	cpu := func(name string, m margin, first, last string) figure {
		return figure{name, "CPU seconds", m, func(d *daemon) float64 { return d.window(first, last).cpuSeconds() }}
	}
	peak := func(name string, first, last string) figure {
		return figure{name, "MB, peak", margin{0.2, 5}, func(d *daemon) float64 { return slices.Max(d.window(first, last).memory()) }}
	}
	disk := func(name string, m margin, first, last string) figure {
		return figure{name, "MB", m, func(d *daemon) float64 { return d.window(first, last).toDisk() }}
	}
	idle := func(d *daemon) window { return d.window(idling, idling) }
	drop := func(d *daemon) window { return d.window(dropFiles.name, dropFiles.name) }
	appOpen := func(d *daemon) window { return d.window(withTheAppOpen, draining) }
	return []figure{
		{"boot, to the first full status", "ms, median", margin{0.25, 5}, func(d *daemon) float64 { return median(d.eachBoot(func(b boot) float64 { return b.milliseconds })) }},
		{"boot cpu", "CPU seconds, median", margin{0.25, 0.05}, func(d *daemon) float64 { return median(d.eachBoot(func(b boot) float64 { return b.cpuSeconds })) }},
		{"idle cpu", "% of a core", margin{0.25, 0.03}, func(d *daemon) float64 { return idle(d).cpuSeconds() / idle(d).took().Seconds() * 100 }},
		{"idle memory", "MB, median", margin{0.2, 5}, func(d *daemon) float64 { return median(idle(d).memory()) }},
		{"idle disk written", "MB an hour", margin{0.5, 0.2}, func(d *daemon) float64 { return idle(d).toDisk() / idle(d).took().Hours() }},
		cpu("things added cpu", margin{0.25, 0.2}, addingThings, addingThings),
		cpu("load cpu", margin{0.2, 1}, underLoad, underLoad),
		cpu("load cpu, app open", margin{0.2, 1}, withTheAppOpen, draining),
		{"load cpu, the open app's commands", "CPU seconds", margin{0.2, 1}, func(d *daemon) float64 { return appOpen(d).watchersCPUSeconds() }},
		{"load, updates shown", "a watcher's", margin{0.25, 10}, func(d *daemon) float64 { return appOpen(d).updates() }},
		{"load, updates' size", "MB, a watcher's", margin{0.25, 1}, func(d *daemon) float64 { return appOpen(d).updatesSize() }},
		peak("load memory", underLoad, draining),
		disk("load disk written", margin{0.25, 0.2}, underLoad, underLoad),
		{"load disk kept", "MB more", margin{0.25, 0.2}, func(d *daemon) float64 { return float64(d.window(underLoad, draining).keptBytes) / megabyte }},
		loadRunsMissed,
		cpu("file edited cpu", margin{0.25, 0.05}, editAFile.name, editAFile.name),
		cpu("files dropped cpu", margin{0.25, 0.05}, dropFiles.name, dropFiles.name),
		cpu("folder gone and back cpu", margin{0.25, 0.05}, takeFolder.name, bringFolder.name),
		cpu("config edited cpu", margin{0.25, 0.05}, addToConfig.name, putConfigBack.name),
		peak("files changing memory", editAFile.name, putConfigBack.name),
		disk("files dropped disk written", margin{0.25, 0.01}, dropFiles.name, dropFiles.name),
		disk("folder gone and back disk written", margin{0.25, 0.01}, takeFolder.name, bringFolder.name),
		{"files dropped, updates shown", "a watcher's", margin{0.5, 1}, func(d *daemon) float64 { return drop(d).updates() }},
		{"files dropped, updates' size", "MB, a watcher's", margin{0.5, 0.2}, func(d *daemon) float64 { return drop(d).updatesSize() }},
		changesMissed(steps),
	}, nil
}
