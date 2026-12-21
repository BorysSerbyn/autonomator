package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const replicas = 2

func main() {
	tests := map[string]func([]*daemon) ([]figure, error){"cost": measureCost, "reads": measureReads}
	if len(os.Args) != 5 || tests[os.Args[1]] == nil {
		fmt.Fprintln(os.Stderr, "usage: perf cost|reads <work folder> <base binary> <candidate binary>")
		os.Exit(2)
	}
	daemons, err := setUp(os.Args[2], map[string]string{"base": os.Args[3], "candidate": os.Args[4]})
	if err != nil {
		fail(err)
	}
	figures, err := tests[os.Args[1]](daemons)
	if err != nil {
		fail(err)
	}
	if report(os.Stdout, figures, daemons) {
		os.Exit(1)
	}
}

func setUp(work string, binaries map[string]string) ([]*daemon, error) {
	var daemons []*daemon
	for _, build := range []string{"base", "candidate"} {
		for n := range replicas {
			daemons = append(daemons, &daemon{
				build: build, binary: binaries[build], home: filepath.Join(work, fmt.Sprintf("%s-%d", build, n+1)), readTimes: map[string][]float64{},
			})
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
			return nil, err
		}
	}
	return daemons, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "perf:", err)
	os.Exit(2)
}
