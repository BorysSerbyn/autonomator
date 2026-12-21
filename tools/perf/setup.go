package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	promptRoutines = 14
	loadEvents     = 1200
	loadPerSecond  = 10
	loadJobEvery   = 5
	loadHooks      = 4
)

func loadRuns() int { return loadEvents / loadJobEvery * loadHooks }

func (d *daemon) setUp() error {
	for _, dir := range []string{"cfg", "src", "tmp"} {
		if err := os.MkdirAll(d.path(dir), 0o755); err != nil {
			return err
		}
	}
	if err := d.writeConfig(); err != nil {
		return err
	}
	if err := d.start(); err != nil {
		return err
	}
	for _, step := range [](func() error){d.addApps, d.addStreams, d.addRoutines, d.addHooks} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) writeConfig() error {
	var c strings.Builder
	c.WriteString("settings:\n  update.auto: false\n  mcp.connect: false\nmcpServers:\n")
	for _, server := range []string{"notes", "files", "tasks"} {
		fmt.Fprintf(&c, "  %s:\n    command: %s\n    args: [--config, %s, mcp, serve, --read-only]\n", server, d.build.binary, d.config())
	}
	return os.WriteFile(d.config(), []byte(c.String()), 0o644)
}

func (d *daemon) script(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755)
}

func (d *daemon) addFrom(kind, name, file, contents string, trust ...string) error {
	if err := os.WriteFile(file, []byte(contents), 0o644); err != nil {
		return err
	}
	verb := map[string]string{"automations": "create"}[kind]
	if verb == "" {
		verb = "add"
	}
	if err := d.run(kind, verb, name, "--from", file); err != nil {
		return err
	}
	return d.run(append([]string{kind, "trust", name}, append(trust, "--yes")...)...)
}

func (d *daemon) addApps() error {
	for _, app := range []string{"notes-app", "photos"} {
		dir := d.path("src", "app-"+app)
		open := d.path(app + ".open")
		for name, body := range map[string]string{"running": "test -e " + open, "start": "touch " + open, "stop": "rm -f " + open} {
			if err := d.script(filepath.Join(dir, name), body); err != nil {
				return err
			}
		}
		if err := d.addFrom("apps", app, filepath.Join(dir, "app.yaml"), "running: ./running\nstart: ./start\nstop: ./stop\n"); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) addStreams() error {
	quiet := "while :; do sleep 3600; done"
	load := fmt.Sprintf(`while [ ! -e %s ]; do sleep 0.2; done
i=0
while [ $i -lt %d ]; do
  i=$((i+1)); type=tick; [ $((i %% %d)) -eq 0 ] && type=job
  echo "{\"id\":\"e$i\",\"type\":\"$type\"}"; sleep %g
done
exec sleep 1000000`, d.path("go"), loadEvents, loadJobEvery, 1.0/loadPerSecond)
	streams := []struct{ name, script, yaml string }{
		{"ticker", quiet, "mode: live\nevents:\n  tick: A tick\n  rare: Something rare\n"},
		{"cal", `echo '{"cursor":"c"}'`, "mode: poll\ninterval: 5m\nevents:\n  meeting.started: A meeting starts\n"},
		{"mail", quiet, "mode: live\nevents:\n  mail.received: Mail comes\n"},
		{"load", load, "mode: live\nevents:\n  tick: A tick nobody hears\n  job: A job to do\n"},
	}
	for _, s := range streams {
		dir := d.path("src", "stream-"+s.name)
		if err := d.script(filepath.Join(dir, "watch"), s.script); err != nil {
			return err
		}
		if err := d.addFrom("streams", s.name, filepath.Join(dir, "stream.yaml"), "executable: ./watch\n"+s.yaml); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) addRoutines() error {
	servers := []string{"notes", "files", "tasks"}
	hour := (time.Now().Hour() + 12) % 24
	for i := 1; i <= promptRoutines; i++ {
		server := servers[i%len(servers)]
		prompt := fmt.Sprintf("---\nautonomator.schedule: \"%d %d * * *\"\nautonomator.servers: [%s]\nautonomator.outcome: {done: It is done., nothingToDo: []}\n---\nLook at my %s and tell me what changed.\n",
			i*3%60, hour, server, server)
		name := fmt.Sprintf("routine-%d", i)
		if err := d.addFrom("automations", name, d.path("src", name+".prompt"), prompt, "--resume"); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) addHooks() error {
	programs := []struct{ name, script, yaml string }{
		{"backup", "true", "schedule: \"15 4 * * *\"\nneeds: [notes-app]\n"},
		{"tidy", "true", "schedule: \"45 5 * * 1\"\nneeds: [photos]\n"},
		{"on-rare-1", "true", "on: {stream: ticker, type: rare}\n"},
		{"on-rare-2", "true", "on: {stream: ticker, type: rare}\n"},
		{"on-meeting", "true", "on: {stream: cal, type: meeting.started}\n"},
		{"on-mail", "true", "on: {stream: mail, type: mail.received}\n"},
	}
	for i := 1; i <= loadHooks; i++ {
		programs = append(programs, struct{ name, script, yaml string }{
			fmt.Sprintf("on-job-%d", i), "cat > /dev/null; echo >> " + d.path("ran"), "on: {stream: load, type: job}\nrate: 3600\n",
		})
	}
	for _, p := range programs {
		dir := d.path("src", "program-"+p.name)
		if err := d.script(filepath.Join(dir, "act"), p.script); err != nil {
			return err
		}
		if err := d.addFrom("automations", p.name, filepath.Join(dir, "automation.yaml"), "executable: ./act\nwrites: false\n"+p.yaml, "--resume"); err != nil {
			return err
		}
	}
	return nil
}

func startLoad(daemons []*daemon) {
	for _, d := range daemons {
		_ = os.WriteFile(d.path("go"), nil, 0o644)
	}
}

func (d *daemon) loadRunsDone() int {
	info, err := os.Stat(d.path("ran"))
	if err != nil {
		return 0
	}
	return int(info.Size())
}
