package main

import (
	"bufio"
	"bytes"
	"os"
	"sync/atomic"
)

type frontend struct{ latest atomic.Pointer[shown] }

type shown struct {
	updates, bytes int64
	dropped        int
}

func (d *daemon) openFrontend() error {
	if err := d.follow(d.frontend.showStatus, "status", "--watch", "--detail", "all"); err != nil {
		return err
	}
	for _, followed := range [][]string{{"status", "--watch", "--detail", "graph"}, {"automations", "list", "--watch"}, {"serve"}} {
		if err := d.follow(func([]byte) {}, followed...); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) follow(each func(line []byte), args ...string) error {
	follower := d.command(args...)
	follower.Stderr = os.Stderr
	if _, err := follower.StdinPipe(); err != nil {
		return err
	}
	out, err := follower.StdoutPipe()
	if err != nil {
		return err
	}
	if err := follower.Start(); err != nil {
		return err
	}
	go func() {
		for lines := bufio.NewReader(out); ; {
			line, err := lines.ReadBytes('\n')
			if err != nil {
				return
			}
			each(line)
		}
	}()
	return nil
}

func (f *frontend) showStatus(line []byte) {
	before := f.shown()
	f.latest.Store(&shown{before.updates + 1, before.bytes + int64(len(line)), bytes.Count(line, []byte(`"key":"automation:`+droppedPrefix))})
}

func (f *frontend) shown() shown {
	if latest := f.latest.Load(); latest != nil {
		return *latest
	}
	return shown{}
}
