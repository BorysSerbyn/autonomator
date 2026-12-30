package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
)

const replicas = 2

func main() {
	tests := map[string]func([]*daemon) ([]figure, error){"cost": measureCost, "reads": measureReads}
	if len(os.Args) != 7 || tests[os.Args[1]] == nil {
		fmt.Fprintln(os.Stderr, "usage: perf cost|reads <what's compared> <work folder> <timeline file> <base binary> <candidate binary>")
		os.Exit(2)
	}
	test, compared, work, timeline := os.Args[1], os.Args[2], os.Args[3], os.Args[4]
	if err := serveModels(); err != nil {
		fail(err)
	}
	daemons, err := setUp(work, map[string]string{"base": os.Args[5], "candidate": os.Args[6]})
	if err != nil {
		fail(err)
	}
	figures, err := tests[test](daemons)
	if err != nil {
		fail(err)
	}
	var table bytes.Buffer
	regressed := report(io.MultiWriter(os.Stdout, &table), figures, daemons)
	if err := writeTimeline(timeline, compared+"\n\n"+table.String(), daemons); err != nil {
		fail(err)
	}
	if regressed {
		os.Exit(1)
	}
}

func serveModels() error {
	listening, err := net.Listen("tcp", modelsAt)
	if err != nil {
		return err
	}
	list := fmt.Sprintf(`{"object":"list","data":[{"id":%q,"object":"model"}]}`, model)
	go func() {
		_ = http.Serve(listening, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, list)
		}))
	}()
	return nil
}

func setUp(work string, binaries map[string]string) ([]*daemon, error) {
	var daemons []*daemon
	for _, build := range []string{"base", "candidate"} {
		for n := range replicas {
			name := fmt.Sprintf("%s-%d", build, n+1)
			daemons = append(daemons, &daemon{build: build, number: n + 1, name: name, binary: binaries[build], home: filepath.Join(work, name)})
		}
	}
	fmt.Printf("Setting up %d daemons, %d of each build, side by side: %d things installed on each, and %d remotes\n", len(daemons), replicas, installedAtSetup, len(remotes))
	return daemons, each(daemons, (*daemon).setUp)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "perf:", err)
	os.Exit(2)
}
