package main

import (
	"fmt"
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
	ms   float64
}

const (
	readSettling = 30 * time.Second
	readAtRest   = 10 * time.Second
	readDropped  = 10 * time.Second
	atRest       = "at rest"
	manyThings   = "with the files dropped"
)

var (
	statusInFull    = read{"status in full", []string{"status", "--detail", "all", "--json"}}
	statusGraph     = read{"graph", []string{"status", "--detail", "graph", "--json"}}
	statusLoops     = read{"control loops", []string{"status", "--detail", "loops", "--json"}}
	statusPlain     = read{"status", []string{"status", "--json"}}
	automationsList = read{"automations list", []string{"automations", "list", "--json"}}
	readsInTurn     = []read{statusInFull, statusGraph, statusLoops, automationsList}
)

func measureReads(daemons []*daemon) ([]figure, error) {
	fmt.Printf("Settling for %s, then each read for a share of the time, from each daemon in turn: at rest for %s, then under the load, then as files are dropped, and with them there for %s\n", readSettling, readAtRest, readDropped)
	m := newMeasurement(daemons)
	if err := m.settle(readSettling); err != nil {
		return nil, err
	}
	m.reading = m.readInTurn
	if err := m.part(atRest, readAtRest, nil); err != nil {
		return nil, err
	}
	if err := m.load(); err != nil {
		return nil, err
	}
	m.reading = m.readAtOnce
	steps := []step{dropFiles}
	if err := m.changeFiles(steps); err != nil {
		return nil, err
	}
	m.reading = m.readInTurn
	if err := m.part(manyThings, readDropped, nil); err != nil {
		return nil, err
	}
	m.end()
	var figures []figure
	for _, during := range []string{atRest, underLoad, withTheAppOpen, manyThings} {
		for _, r := range readsInTurn {
			figures = append(figures, figure{r.name + ", " + during, "ms, median", margin{0.25, 2}, func(d *daemon) float64 {
				return median(d.readTimes(r, during))
			}})
		}
	}
	return append(figures, figure{statusPlain.name + ", " + dropFiles.name, "ms, slowest", margin{0.25, 100}, func(d *daemon) float64 {
		return slices.Max(d.readTimes(statusPlain, dropFiles.name))
	}}, loadRunsMissed, changesMissed(steps)), nil
}

func (m *measurement) readInTurn(over time.Time) error {
	share := time.Until(over) / time.Duration(len(readsInTurn))
	for _, r := range readsInTurn {
		shared := time.Now().Add(share)
		for round := 0; round == 0 || time.Now().Before(shared); round++ {
			for turn := range m.daemons {
				if err := m.read(m.daemons[(turn+round)%len(m.daemons)], r); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (m *measurement) readAtOnce(over time.Time) error {
	return each(m.daemons, func(d *daemon) error {
		for time.Now().Before(over) {
			if err := m.read(d, statusPlain); err != nil {
				return err
			}
		}
		return nil
	})
}

func (m *measurement) read(d *daemon, r read) error {
	asked := time.Now()
	if err := d.run(r.args...); err != nil {
		return err
	}
	d.now().readings = append(d.now().readings, reading{asked.Sub(m.began), r.name, float64(time.Since(asked).Microseconds()) / 1000})
	return nil
}

func (d *daemon) readTimes(of read, during string) []float64 {
	var times []float64
	for _, r := range d.parts[d.partCalled(during)].readings {
		if r.read == of.name {
			times = append(times, r.ms)
		}
	}
	return times
}
