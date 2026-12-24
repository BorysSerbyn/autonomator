package main

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"
)

type timeline struct {
	daemons []*daemon
	reads   []read
	began   time.Time
	ticker  *time.Ticker

	mu       sync.Mutex
	at       []time.Duration
	parts    []part
	readings []reading
}

type part struct {
	name string
	from int
	kept map[*daemon]int64
}

func newTimeline(daemons []*daemon) *timeline {
	t := &timeline{daemons: daemons, began: time.Now(), ticker: time.NewTicker(time.Second)}
	go func() {
		for range t.ticker.C {
			t.mu.Lock()
			t.sample()
			t.mu.Unlock()
		}
	}()
	return t
}

func (t *timeline) sample() {
	t.at = append(t.at, time.Since(t.began))
	for _, d := range t.daemons {
		u, err := d.usage()
		if err != nil {
			fail(err)
		}
		d.samples = append(d.samples, u)
	}
}

func (t *timeline) begin(name string) {
	p := part{name: name, kept: map[*daemon]int64{}}
	for _, d := range t.daemons {
		p.kept[d] = bytesKept(d.path("cfg"))
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sample()
	p.from = len(t.at) - 1
	t.parts = append(t.parts, p)
}

func (t *timeline) part(name string, length time.Duration, do func(*daemon) error) error {
	t.begin(name)
	over := time.Now().Add(length)
	if do != nil {
		if err := each(t.daemons, do); err != nil {
			return err
		}
	}
	if err := t.readUntil(over); err != nil {
		return err
	}
	time.Sleep(time.Until(over))
	return nil
}

func (t *timeline) end() {
	t.begin("the end")
	t.ticker.Stop()
}

type window struct {
	samples               []usage
	took                  time.Duration
	keptBefore, keptAfter int64
}

func (t *timeline) window(d *daemon, first, last string) window {
	from := slices.IndexFunc(t.parts, func(p part) bool { return p.name == first })
	to := slices.IndexFunc(t.parts, func(p part) bool { return p.name == last }) + 1
	i, j := t.parts[from].from, t.parts[to].from
	return window{d.samples[i : j+1], t.at[j] - t.at[i], t.parts[from].kept[d], t.parts[to].kept[d]}
}

func (w window) last() usage { return w.samples[len(w.samples)-1] }

func (w window) cpuSeconds() float64 { return w.last().cpuSeconds - w.samples[0].cpuSeconds }

func (w window) written() float64 {
	return float64(w.last().writtenBytes-w.samples[0].writtenBytes) / megabyte
}

func (w window) updates() float64 {
	return float64(w.last().shown.updates - w.samples[0].shown.updates)
}

func (w window) updatesSize() float64 {
	return float64(w.last().shown.bytes-w.samples[0].shown.bytes) / megabyte
}

func (w window) memory() []float64 {
	megabytes := make([]float64, len(w.samples))
	for i, u := range w.samples {
		megabytes[i] = float64(u.rssBytes) / megabyte
	}
	return megabytes
}

var columns = []struct {
	name, meaning string
	of            func(row window) float64
}{
	{"cpu", "CPU used since the row above, % of a core", func(row window) float64 { return row.cpuSeconds() / row.took.Seconds() * 100 }},
	{"mem", "memory, MB", func(row window) float64 { return float64(row.last().rssBytes) / megabyte }},
	{"out", "written since the row above, to disk and to the open app, KB", func(row window) float64 { return row.written() * megabyte / kilobyte }},
	{"upd", "updates the open app's status --watch got since the row above", window.updates},
	{"got", "the size of those updates, KB", func(row window) float64 { return row.updatesSize() * megabyte / kilobyte }},
	{"new", fmt.Sprintf("how many of the %d files dropped the open app shows", filesDropped), func(row window) float64 { return float64(row.last().shown.dropped) }},
}

func (t *timeline) writeTo(path, table string) error {
	var out bytes.Buffer
	fmt.Fprintln(&out, table+"\nb1 and b2 are the base daemons, c1 and c2 the candidate ones, and s is seconds. A blank line is where the next part begins.")
	for _, c := range columns {
		fmt.Fprintf(&out, "%s: %s\n", c.name, c.meaning)
	}
	fmt.Fprintf(&out, "\nEach boot before it: ms to the first status, and the CPU seconds used %s later\n", bootWork)
	for _, d := range t.daemons {
		fmt.Fprintf(&out, "%s", d.short())
		for _, b := range d.boots {
			fmt.Fprintf(&out, "  %.0f/%.2f", b.milliseconds, b.cpuSeconds)
		}
		fmt.Fprintln(&out)
	}
	fmt.Fprintf(&out, "\n%7s", "s")
	for _, c := range columns {
		for _, d := range t.daemons {
			fmt.Fprintf(&out, "%8s", c.name+"."+d.short())
		}
	}
	fmt.Fprintln(&out, "  part")
	for p, part := range t.parts[:len(t.parts)-1] {
		fmt.Fprintln(&out)
		for i := part.from + 1; i <= t.parts[p+1].from; i++ {
			fmt.Fprintf(&out, "%7.1f", t.at[i].Seconds())
			for _, c := range columns {
				for _, d := range t.daemons {
					fmt.Fprintf(&out, "%8.1f", c.of(window{samples: d.samples[i-1 : i+1], took: t.at[i] - t.at[i-1]}))
				}
			}
			fmt.Fprintf(&out, "  %s\n", part.name)
		}
	}
	t.writeReadings(&out)
	return os.WriteFile(path, out.Bytes(), 0o644)
}
