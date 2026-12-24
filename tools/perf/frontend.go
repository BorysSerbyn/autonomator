package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
)

type frontend struct {
	mu       sync.Mutex
	watchers []*follower
	status   []byte
	shown    shown
	session  *follower
}

type shown struct {
	updates, updatesBytes int64
	dropped               int
}

type follower struct {
	process *exec.Cmd
	input   io.Closer
	leaving atomic.Bool
}

func (d *daemon) openFrontend() error {
	for _, watched := range []struct {
		args   []string
		onLine func([]byte)
	}{
		{[]string{"status", "--watch", "--detail", "all"}, d.frontend.show},
		{[]string{"status", "--watch", "--detail", "graph"}, func([]byte) {}},
		{[]string{"automations", "list", "--watch"}, func([]byte) {}},
	} {
		watcher, err := d.follow(watched.onLine, watched.args...)
		if err != nil {
			return err
		}
		d.frontend.mu.Lock()
		d.frontend.watchers = append(d.frontend.watchers, watcher)
		d.frontend.mu.Unlock()
	}
	session, err := d.follow(func([]byte) {}, "serve")
	d.frontend.session = session
	return err
}

func (d *daemon) follow(onLine func([]byte), args ...string) (*follower, error) {
	f := &follower{process: d.command(args...)}
	var complaints bytes.Buffer
	f.process.Stderr = &complaints
	input, err := f.process.StdinPipe()
	if err != nil {
		return nil, err
	}
	f.input = input
	out, err := f.process.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := f.process.Start(); err != nil {
		return nil, err
	}
	go func() {
		lines := bufio.NewReader(out)
		for {
			line, err := lines.ReadBytes('\n')
			if err != nil {
				break
			}
			onLine(line)
		}
		if ended := f.process.Wait(); !f.leaving.Load() {
			fail(fmt.Errorf("%s: `%s` ended while it was being measured (%v)\n%s", d.name, strings.Join(args, " "), ended, complaints.String()))
		}
	}()
	return f, nil
}

func (f *follower) leave() error {
	f.leaving.Store(true)
	return f.input.Close()
}

func (f *frontend) show(status []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
	f.shown = shown{f.shown.updates + 1, f.shown.updatesBytes + int64(len(status)), bytes.Count(status, thingKey(droppedThing))}
}

func (f *frontend) shows(thing string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return bytes.Count(f.status, thingKey(thing))
}

func thingKey(starts string) []byte { return []byte(`"key":"` + starts) }

func (f *frontend) now() (shown, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var read int64
	for _, watcher := range f.watchers {
		bytes, err := procField(watcher.process.Process.Pid, "io", "rchar:")
		if err != nil {
			return f.shown, 0, err
		}
		read += bytes
	}
	return f.shown, read, nil
}
