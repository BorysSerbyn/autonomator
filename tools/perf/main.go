package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const replicas = 2

func main() {
	tests := map[string]func(*timeline) ([]figure, error){"cost": measureCost, "reads": measureReads}
	if len(os.Args) != 6 || tests[os.Args[1]] == nil {
		fmt.Fprintln(os.Stderr, "usage: perf cost|reads <work folder> <timeline file> <base binary> <candidate binary>")
		os.Exit(2)
	}
	daemons, err := setUp(os.Args[2], map[string]string{"base": os.Args[4], "candidate": os.Args[5]})
	if err != nil {
		fail(err)
	}
	t := newTimeline(daemons)
	figures, err := tests[os.Args[1]](t)
	if err != nil {
		fail(err)
	}
	var table bytes.Buffer
	regressed := report(io.MultiWriter(os.Stdout, &table), figures, daemons)
	if err := t.writeTo(os.Args[3], table.String()); err != nil {
		fail(err)
	}
	if regressed {
		os.Exit(1)
	}
}

func setUp(work string, binaries map[string]string) ([]*daemon, error) {
	var daemons []*daemon
	for _, build := range []string{"base", "candidate"} {
		for n := range replicas {
			name := fmt.Sprintf("%s-%d", build, n+1)
			daemons = append(daemons, &daemon{build: build, number: n + 1, name: name, binary: binaries[build], home: filepath.Join(work, name)})
		}
	}
	fmt.Printf("Setting up %d daemons, %d of each build, side by side: %d things installed on each, %d remotes, and %d timed boots\n", len(daemons), replicas, installedAtSetup, len(remotes), timedBoots)
	if err := each(daemons, (*daemon).setUp); err != nil {
		return nil, err
	}
	return daemons, timeBoots(daemons)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "perf:", err)
	os.Exit(2)
}
