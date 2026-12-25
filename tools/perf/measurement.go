package main

import (
	"slices"
	"sync"
	"time"
)

type measurement struct {
	daemons []*daemon
	reading func(over time.Time) error
	began   time.Time
	ticker  *time.Ticker
	mu      sync.Mutex
}

type part struct {
	name      string
	keptBytes int64
	samples   []sample
	readings  []reading
	missed    int
}

type sample struct {
	at time.Duration
	usage
	shown
	watchers watchersUsage
}

func newMeasurement(daemons []*daemon) *measurement {
	m := &measurement{daemons: daemons, began: time.Now(), ticker: time.NewTicker(time.Second)}
	m.begin("settling")
	go func() {
		for range m.ticker.C {
			m.mu.Lock()
			for _, d := range m.daemons {
				d.now().samples = append(d.now().samples, d.sampled(m.began))
			}
			m.mu.Unlock()
		}
	}()
	return m
}

func (m *measurement) begin(name string) {
	begun := make([]part, len(m.daemons))
	for i, d := range m.daemons {
		begun[i] = part{name: name, keptBytes: bytesKept(d.path("cfg"))}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, d := range m.daemons {
		first := d.sampled(m.began)
		if len(d.parts) > 0 {
			d.now().samples = append(d.now().samples, first)
		}
		begun[i].samples = []sample{first}
		d.parts = append(d.parts, begun[i])
	}
}

func (m *measurement) settle(length time.Duration) error {
	time.Sleep(length)
	return each(m.daemons, (*daemon).healthy)
}

func (m *measurement) part(name string, length time.Duration, do func(*daemon) error) error {
	m.begin(name)
	over := time.Now().Add(length)
	if do != nil {
		if err := each(m.daemons, do); err != nil {
			return err
		}
	}
	if m.reading != nil {
		if err := m.reading(over); err != nil {
			return err
		}
	}
	time.Sleep(time.Until(over))
	return nil
}

func (m *measurement) end() {
	m.begin("the end")
	m.ticker.Stop()
}

func (d *daemon) now() *part { return &d.parts[len(d.parts)-1] }

func (d *daemon) sampled(since time.Time) sample {
	used, err := d.usage()
	if err != nil {
		fail(err)
	}
	shown, watchers, err := d.frontend.now()
	if err != nil {
		fail(err)
	}
	return sample{time.Since(since), used, shown, watchers}
}

func (d *daemon) partCalled(name string) int {
	return slices.IndexFunc(d.parts, func(p part) bool { return p.name == name })
}

type window struct {
	samples   []sample
	keptBytes int64
}

func (d *daemon) window(first, last string) window {
	from, to := d.partCalled(first), d.partCalled(last)
	var samples []sample
	for _, p := range d.parts[from : to+1] {
		samples = append(samples, p.samples...)
	}
	return window{samples, d.parts[to+1].keptBytes - d.parts[from].keptBytes}
}

func (w window) first() sample { return w.samples[0] }

func (w window) last() sample { return w.samples[len(w.samples)-1] }

func (w window) took() time.Duration { return w.last().at - w.first().at }

func (w window) cpuSeconds() float64 { return w.last().cpuSeconds - w.first().cpuSeconds }

func (w window) watchersCPUSeconds() float64 {
	return w.last().watchers.cpuSeconds - w.first().watchers.cpuSeconds
}

func (w window) toDisk() float64 {
	return float64(w.last().diskBytes()-w.first().diskBytes()) / megabyte
}

func (w window) updates() float64 { return float64(w.last().updates - w.first().updates) }

func (w window) updatesSize() float64 {
	return float64(w.last().updatesBytes-w.first().updatesBytes) / megabyte
}

func (w window) memory() []float64 {
	megabytes := make([]float64, len(w.samples))
	for i, s := range w.samples {
		megabytes[i] = float64(s.rssBytes) / megabyte
	}
	return megabytes
}

func (s sample) diskBytes() int64 { return s.writtenBytes - s.watchers.readBytes }
