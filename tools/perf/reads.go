package main

import (
	"fmt"
	"time"
)

var reads = []struct {
	name string
	args []string
}{
	{"status in full", []string{"status", "--detail", "graph", "--json"}},
	{"automations list", []string{"automations", "list", "--json"}},
}

const (
	readSettling = 30 * time.Second
	readAtRest   = 10 * time.Second
	loadRampUp   = 10 * time.Second
)

func measureReads(daemons []*daemon) ([]figure, error) {
	fmt.Printf("Settling for %s, then each read from each daemon in turn: at rest for %s, and under the load from %s in until its %d events are printed (%s)\n",
		readSettling, readAtRest, loadRampUp, loadEvents, loadPrinting)
	time.Sleep(readSettling)
	if err := allHealthy(daemons); err != nil {
		return nil, err
	}
	atRest, err := timeReads(daemons, "at rest", readAtRest)
	if err != nil {
		return nil, err
	}
	startLoad(daemons)
	time.Sleep(loadRampUp)
	underLoad, err := timeReads(daemons, "under load", loadPrinting-loadRampUp)
	if err != nil {
		return nil, err
	}
	time.Sleep(loadDraining)
	return append(append(atRest, underLoad...), loadRunsMissed), nil
}

func timeReads(daemons []*daemon, condition string, length time.Duration) ([]figure, error) {
	var figures []figure
	for _, read := range reads {
		name := read.name + ", " + condition
		figures = append(figures, figure{name, "ms, median", margin{0.25, 2}, func(d *daemon) float64 { return median(d.readTimes[name]) }})
	}
	began := time.Now()
	for round := 0; round == 0 || time.Since(began) < length; round++ {
		for f, read := range reads {
			for i := range daemons {
				d := daemons[(i+round)%len(daemons)]
				started := time.Now()
				if err := d.run(read.args...); err != nil {
					return nil, err
				}
				if round > 0 {
					d.readTimes[figures[f].name] = append(d.readTimes[figures[f].name], float64(time.Since(started).Microseconds())/1000)
				}
			}
		}
	}
	return figures, nil
}
