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
	loadRampUp   = 10 * time.Second
	readRounds   = 40
)

func measureReads(daemons []*daemon) ([]measure, error) {
	fmt.Printf("Settling for %s, then %d rounds of each read from each daemon in turn, at rest, and again %s into the load\n", readSettling, readRounds, loadRampUp)
	time.Sleep(readSettling)
	atRest, err := timeReads(daemons, "at rest")
	if err != nil {
		return nil, err
	}
	startLoad(daemons)
	time.Sleep(loadRampUp)
	underLoad, err := timeReads(daemons, "under load")
	if err != nil {
		return nil, err
	}
	return append(atRest, underLoad...), nil
}

func timeReads(daemons []*daemon, condition string) ([]measure, error) {
	measures := make([]measure, len(reads))
	took := make([][][]float64, len(reads))
	for r, read := range reads {
		measures[r] = measure{name: read.name + ", " + condition, unit: "ms, median", margin: margin{0.25, 2}}
		took[r] = make([][]float64, len(daemons))
	}
	for round := range readRounds + 1 {
		for r, read := range reads {
			for i := range daemons {
				n := (i + round) % len(daemons)
				began := time.Now()
				if err := daemons[n].run(read.args...); err != nil {
					return nil, err
				}
				if round > 0 {
					took[r][n] = append(took[r][n], float64(time.Since(began).Microseconds())/1000)
				}
			}
		}
	}
	for r := range reads {
		for n, d := range daemons {
			measures[r].add(d, median(took[r][n]))
		}
	}
	return measures, nil
}
