package main

import (
	"fmt"
	"io"
	"slices"
	"time"
)

type read struct {
	name string
	args []string
}

type reading struct {
	at   time.Duration
	read string
	part string
	ms   map[*daemon]float64
}

const (
	readSettling = 30 * time.Second
	readAtRest   = 10 * time.Second
	atRest       = "at rest"
)

func measureReads(t *timeline) ([]figure, error) {
	fmt.Printf("Settling for %s, then each read from each daemon in turn: at rest for %s, then under the load, then as files change\n", readSettling, readAtRest)
	if err := t.part("settling", readSettling, nil); err != nil {
		return nil, err
	}
	if err := each(t.daemons, (*daemon).healthy); err != nil {
		return nil, err
	}
	t.reads = []read{
		{"status in full", []string{"status", "--detail", "graph", "--json"}},
		{"automations list", []string{"automations", "list", "--json"}},
	}
	if err := t.part(atRest, readAtRest, nil); err != nil {
		return nil, err
	}
	if err := t.load(); err != nil {
		return nil, err
	}
	if err := t.changeFiles(); err != nil {
		return nil, err
	}
	var figures []figure
	for _, during := range []struct {
		part, taking string
		of           func([]float64) float64
	}{
		{atRest, "median", median},
		{underLoad, "median", median},
		{withTheAppOpen, "median", median},
		{droppingFiles, "slowest", slices.Max[[]float64]},
	} {
		for _, r := range t.reads {
			figures = append(figures, figure{r.name + ", " + during.part, "ms, " + during.taking, margin{0.25, 2}, func(d *daemon) float64 {
				return during.of(t.readTimes(d, r, during.part))
			}})
		}
	}
	return append(figures, loadRunsMissed, t.filesMissed()), nil
}

func (t *timeline) readUntil(over time.Time) error {
	for round := 0; len(t.reads) > 0 && time.Now().Before(over); round++ {
		for _, r := range t.reads {
			this := reading{at: time.Since(t.began), read: r.name, part: t.parts[len(t.parts)-1].name, ms: map[*daemon]float64{}}
			for turn := range t.daemons {
				d := t.daemons[(turn+round)%len(t.daemons)]
				started := time.Now()
				if err := d.run(r.args...); err != nil {
					return err
				}
				this.ms[d] = float64(time.Since(started).Microseconds()) / 1000
			}
			t.readings = append(t.readings, this)
		}
	}
	return nil
}

func (t *timeline) readTimes(d *daemon, r read, part string) []float64 {
	var times []float64
	for _, taken := range t.readings {
		if taken.part == part && taken.read == r.name {
			times = append(times, taken.ms[d])
		}
	}
	return times
}

func (t *timeline) writeReadings(out io.Writer) {
	if len(t.readings) == 0 {
		return
	}
	fmt.Fprintf(out, "\nEvery read: when its round began, and how long each daemon took to answer, ms\n\n%7s", "s")
	for _, d := range t.daemons {
		fmt.Fprintf(out, "%8s", d.short())
	}
	fmt.Fprintln(out, "  read, part")
	before := ""
	for _, r := range t.readings {
		if r.part != before {
			fmt.Fprintln(out)
		}
		before = r.part
		fmt.Fprintf(out, "%7.1f", r.at.Seconds())
		for _, d := range t.daemons {
			fmt.Fprintf(out, "%8.1f", r.ms[d])
		}
		fmt.Fprintf(out, "  %s, %s\n", r.read, r.part)
	}
}
