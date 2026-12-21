package main

import (
	"fmt"
	"slices"
	"time"
)

const (
	settling   = time.Minute
	idleWindow = 3 * time.Minute
	megabyte   = 1e6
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

func measureCost(daemons []*daemon) ([]figure, error) {
	fmt.Printf("Settling for %s, then idle for %s, then the load: %d events in %s, %d of them heard by %d hooks (%d runs)\n",
		settling, idleWindow, loadEvents, loadPrinting, loadEvents/loadJobEvery, loadHooks, loadRuns)
	time.Sleep(settling)
	if err := allHealthy(daemons); err != nil {
		return nil, err
	}
	if err := watch(daemons, idleWindow, func(d *daemon) *window { return &d.idle }); err != nil {
		return nil, err
	}
	fmt.Println("Idle measured; now the load")
	startLoad(daemons)
	if err := watch(daemons, loadPrinting+loadDraining, func(d *daemon) *window { return &d.load }); err != nil {
		return nil, err
	}
	return []figure{
		{"idle cpu", "% of a core", margin{0.5, 0.05}, func(d *daemon) float64 { return d.idle.cpuSeconds() / d.idle.took.Seconds() * 100 }},
		{"idle memory", "MB, median", margin{0.2, 5}, func(d *daemon) float64 { return median(d.idle.rss) / megabyte }},
		{"idle disk written", "MB an hour", margin{0.5, 1}, func(d *daemon) float64 { return d.idle.writtenBytes() / d.idle.took.Hours() / megabyte }},
		{"load cpu", "CPU seconds", margin{0.2, 1}, func(d *daemon) float64 { return d.load.cpuSeconds() }},
		{"load memory", "MB, peak", margin{0.2, 5}, func(d *daemon) float64 { return slices.Max(d.load.rss) / megabyte }},
		{"load disk written", "MB", margin{0.25, 1}, func(d *daemon) float64 { return d.load.writtenBytes() / megabyte }},
		{"load disk kept", "MB more", margin{0.25, 0.5}, func(d *daemon) float64 { return float64(d.load.keptAfter-d.load.keptBefore) / megabyte }},
		loadRunsMissed,
	}, nil
}

func watch(daemons []*daemon, length time.Duration, windowOf func(*daemon) *window) error {
	for _, d := range daemons {
		u, err := d.usage()
		if err != nil {
			return err
		}
		w := windowOf(d)
		w.start, w.keptBefore = u, bytesKept(d.path("cfg"))
	}
	began := time.Now()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for now := range tick.C {
		for _, d := range daemons {
			u, err := d.usage()
			if err != nil {
				return err
			}
			w := windowOf(d)
			w.end, w.rss = u, append(w.rss, float64(u.rssBytes))
		}
		if now.Sub(began) >= length {
			break
		}
	}
	for _, d := range daemons {
		w := windowOf(d)
		w.took, w.keptAfter = time.Since(began), bytesKept(d.path("cfg"))
	}
	return nil
}
