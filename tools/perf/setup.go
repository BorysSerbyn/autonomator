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
	loadPrinting   = loadEvents / loadPerSecond * time.Second
	loadJobEvery   = 5
	loadHooks      = 4
	loadRuns       = loadEvents / loadJobEvery * loadHooks
	loadDraining   = 30 * time.Second
	remoteRunEvery = 10 * time.Second
)

var farFromNow = (time.Now().Hour() + 12) % 24

var loadRunsMissed = figure{"load runs missed", fmt.Sprintf("of %d", loadRuns), margin{}, func(d *daemon) float64 {
	return float64(loadRuns - d.loadRunsDone())
}}

func (d *daemon) setUp() error {
	if err := d.addRemote(); err != nil {
		return err
	}
	if err := d.startWith(d.configured()); err != nil {
		return err
	}
	for _, step := range [](func() error){d.addApps, d.addStreams, d.addPrompts, d.addPrograms} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) startWith(config string) error {
	for _, dir := range []string{"cfg", "src", "tmp"} {
		if err := os.MkdirAll(d.path(dir), 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(d.config(), []byte(config), 0o644); err != nil {
		return err
	}
	return d.start()
}

func (d *daemon) addRemote() error {
	there := &daemon{build: d.build + " remote", binary: d.binary, home: d.path("there")}
	if err := there.startWith(settings); err != nil {
		return err
	}
	beat := fmt.Sprintf(`i=0
while :; do i=$((i+1)); echo "{\"id\":\"b$i\",\"type\":\"beat\"}"; sleep %g; done`, remoteRunEvery.Seconds())
	if err := there.addStream("beat", beat, "mode: live\nevents:\n  beat: A beat\n"); err != nil {
		return err
	}
	if err := there.addProgram("on-beat", "true", "on: {stream: beat, type: beat}\nrate: 3600\n"); err != nil {
		return err
	}
	return script(d.path("bin", "ssh"), fmt.Sprintf("while [ \"$1\" != -- ]; do shift; done\nshift 3\nexec env HOME=%s %s --config %s \"$@\"", there.home, there.binary, there.config()))
}

const settings = "settings:\n  update.auto: false\n  mcp.connect: false\n" +
	"  llm.backend: api\n  llm.api.url: http://127.0.0.1:9/v1\n  llm.api.model: unused\n"

func (d *daemon) configured() string {
	var c strings.Builder
	c.WriteString(settings + "remotes:\n  there: {destination: there, command: autono}\nmcpServers:\n")
	for _, server := range []string{"notes", "files", "tasks"} {
		fmt.Fprintf(&c, "  %s:\n    command: %s\n    args: [--config, %s, mcp, serve, --read-only]\n", server, d.binary, d.config())
	}
	return c.String()
}

func script(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755)
}

func (d *daemon) addFrom(kind, verb, name, file, contents string, trust ...string) error {
	if err := os.WriteFile(file, []byte(contents), 0o644); err != nil {
		return err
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
			if err := script(filepath.Join(dir, name), body); err != nil {
				return err
			}
		}
		if err := d.addFrom("apps", "add", app, filepath.Join(dir, "app.yaml"), "running: ./running\nstart: ./start\nstop: ./stop\n"); err != nil {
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
		if err := d.addStream(s.name, s.script, s.yaml); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) addStream(name, body, yaml string) error {
	dir := d.path("src", "stream-"+name)
	if err := script(filepath.Join(dir, "watch"), body); err != nil {
		return err
	}
	return d.addFrom("streams", "add", name, filepath.Join(dir, "stream.yaml"), "executable: ./watch\n"+yaml)
}

func (d *daemon) addPrompts() error {
	servers := []string{"notes", "files", "tasks"}
	for i := 1; i <= promptRoutines; i++ {
		server := servers[i%len(servers)]
		prompt := fmt.Sprintf("---\nautonomator.schedule: \"%d %d * * *\"\nautonomator.servers: [%s]\nautonomator.outcome: {done: It is done., nothingToDo: []}\n---\nLook at my %s and tell me what changed.\n",
			i*3%60, farFromNow, server, server)
		name := fmt.Sprintf("routine-%d", i)
		if err := d.addFrom("automations", "create", name, d.path("src", name+".prompt"), prompt, "--resume"); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) addPrograms() error {
	programs := []struct{ name, script, yaml string }{
		{"backup", "true", fmt.Sprintf("schedule: \"15 %d * * *\"\nneeds: [notes-app]\n", farFromNow)},
		{"tidy", "true", fmt.Sprintf("schedule: \"45 %d * * 1\"\nneeds: [photos]\n", farFromNow)},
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
		if err := d.addProgram(p.name, p.script, p.yaml); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) addProgram(name, body, yaml string) error {
	dir := d.path("src", "program-"+name)
	if err := script(filepath.Join(dir, "act"), body); err != nil {
		return err
	}
	return d.addFrom("automations", "create", name, filepath.Join(dir, "automation.yaml"), "executable: ./act\nwrites: false\n"+yaml, "--resume")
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
