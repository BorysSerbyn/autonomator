package main

import (
	"fmt"
	"slices"
	"time"
)

const (
	settling     = time.Minute
	idleWindow   = 3 * time.Minute
	loadDraining = 30 * time.Second
	megabyte     = 1e6
)

type window struct {
	start, end usage
	took       time.Duration
	rss        []float64
	keptBefore int64
	keptAfter  int64
}

func (w window) cpuSeconds() float64   { return w.end.cpuSeconds - w.start.cpuSeconds }
func (w window) writtenBytes() float64 { return float64(w.end.writtenBytes - w.start.writtenBytes) }

func measureCost(daemons []*daemon) ([]measure, error) {
	fmt.Printf("Settling for %s, then idle for %s, then the load: %d events in %ds, %d of them heard by %d hooks (%d runs)\n",
		settling, idleWindow, loadEvents, loadEvents/loadPerSecond, loadEvents/loadJobEvery, loadHooks, loadRuns())
	time.Sleep(settling)
	idle, err := watch(daemons, idleWindow, func() {})
	if err != nil {
		return nil, err
	}
	fmt.Println("Idle measured; now the load")
	load, err := watch(daemons, time.Duration(loadEvents/loadPerSecond)*time.Second+loadDraining, func() { startLoad(daemons) })
	if err != nil {
		return nil, err
	}
	measures := []measure{
		{name: "idle cpu", unit: "% of a core", margin: margin{0.5, 0.05}},
		{name: "idle memory", unit: "MB, median", margin: margin{0.2, 5}},
		{name: "idle disk written", unit: "MB an hour", margin: margin{0.5, 1}},
		{name: "load cpu", unit: "CPU seconds", margin: margin{0.2, 1}},
		{name: "load memory", unit: "MB, peak", margin: margin{0.2, 5}},
		{name: "load disk written", unit: "MB", margin: margin{0.25, 1}},
		{name: "load disk kept", unit: "MB more", margin: margin{0.25, 0.5}},
		{name: "load runs missed", unit: fmt.Sprintf("of %d", loadRuns())},
	}
	for n, d := range daemons {
		atRest, loaded := idle[n], load[n]
		values := []float64{
			atRest.cpuSeconds() / atRest.took.Seconds() * 100,
			median(atRest.rss) / megabyte,
			atRest.writtenBytes() / atRest.took.Hours() / megabyte,
			loaded.cpuSeconds(),
			slices.Max(loaded.rss) / megabyte,
			loaded.writtenBytes() / megabyte,
			float64(loaded.keptAfter-loaded.keptBefore) / megabyte,
			float64(loadRuns() - d.loadRunsDone()),
		}
		for m := range measures {
			measures[m].add(d, values[m])
		}
	}
	return measures, nil
}

func watch(daemons []*daemon, length time.Duration, begin func()) ([]window, error) {
	windows := make([]window, len(daemons))
	for i, d := range daemons {
		u, err := d.usage()
		if err != nil {
			return nil, err
		}
		windows[i].start, windows[i].keptBefore = u, bytesKept(d.path("cfg"))
	}
	began := time.Now()
	begin()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for now := range tick.C {
		for i, d := range daemons {
			u, err := d.usage()
			if err != nil {
				return nil, err
			}
			windows[i].end = u
			windows[i].rss = append(windows[i].rss, float64(u.rssBytes))
		}
		if now.Sub(began) >= length {
			break
		}
	}
	for i, d := range daemons {
		windows[i].took = time.Since(began)
		windows[i].keptAfter = bytesKept(d.path("cfg"))
	}
	return windows, nil
}
