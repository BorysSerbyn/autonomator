package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const replicas = 2

type build struct {
	name   string
	binary string
	isBase bool
}

func main() { os.Exit(run()) }

func run() int {
	if len(os.Args) != 6 || (os.Args[1] != "cost" && os.Args[1] != "reads") {
		fmt.Fprintln(os.Stderr, "usage: perf cost|reads <work folder> <base binary> <candidate binary> <what is compared>")
		return 2
	}
	test, work := os.Args[1], os.Args[2]
	builds := []build{{name: "base", binary: os.Args[3], isBase: true}, {name: "candidate", binary: os.Args[4]}}
	fmt.Printf("%s: %s\n", test, os.Args[5])
	daemons, err := setUp(work, builds)
	defer func() {
		for _, d := range daemons {
			d.stop()
		}
	}()
	if err != nil {
		return fail(err)
	}
	measureTest := map[string]func([]*daemon) ([]measure, error){"cost": measureCost, "reads": measureReads}[test]
	measures, err := measureTest(daemons)
	if err != nil {
		return fail(err)
	}
	if report(os.Stdout, measures) {
		return 1
	}
	return 0
}

func setUp(work string, builds []build) ([]*daemon, error) {
	var daemons []*daemon
	for _, b := range builds {
		for n := range replicas {
			daemons = append(daemons, &daemon{build: b, home: filepath.Join(work, fmt.Sprintf("%s-%d", b.name, n+1))})
		}
	}
	fmt.Printf("Setting up %d daemons: %d of each build, side by side\n", len(daemons), replicas)
	errs := make([]error, len(daemons))
	var wg sync.WaitGroup
	for i, d := range daemons {
		wg.Go(func() { errs[i] = d.setUp() })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return daemons, err
		}
	}
	return daemons, nil
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, "perf:", err)
	return 2
}
