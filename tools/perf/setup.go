package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	addedLater     = "added"
	routineName    = "routine-"
	promptRoutines = 100
	remoteRunEvery = 10 * time.Second
)

var (
	installedAtSetup = promptRoutines + len(apps) + len(streams) + len(programs) + loadHooks
	remotes          = []string{"busy", "quiet-1", "quiet-2"}
	plugins          = []string{"notes", "files", "tasks"}
	apps             = []string{"notes-app", "photos"}
	farFromNow       = (time.Now().Hour() + 12) % 24
)

type executable struct{ name, script, yaml string }

const (
	bigPlugin       = "files"
	itsDependencies = 200
	filesInEach     = 100
)

var quiet = "while :; do sleep 3600; done"

var streams = []executable{
	{"ticker", quiet, "mode: live\nevents:\n  tick: A tick\n  rare: Something rare\n"},
	{"cal", `echo '{"cursor":"c"}'`, "mode: poll\ninterval: 5m\nevents:\n  meeting.started: A meeting starts\n"},
	{"mail", quiet, "mode: live\nevents:\n  mail.received: Mail comes\n"},
	loadStream,
}

var programs = []executable{
	{"backup", "true", fmt.Sprintf("schedule: \"15 %d * * *\"\nneeds: [notes-app]\n", farFromNow)},
	{"tidy", "true", fmt.Sprintf("schedule: \"45 %d * * 1\"\nneeds: [photos]\n", farFromNow)},
	{"on-rare-1", "true", "on: {stream: ticker, type: rare}\n"},
	{"on-rare-2", "true", "on: {stream: ticker, type: rare}\n"},
	{"on-meeting", "true", "on: {stream: cal, type: meeting.started}\n"},
	{"on-mail", "true", "on: {stream: mail, type: mail.received}\n"},
}

func (d *daemon) setUp() error {
	for _, remote := range append(remotes, addedLater) {
		if err := d.addRemote(remote); err != nil {
			return err
		}
	}
	if err := d.addSSH(); err != nil {
		return err
	}
	if err := d.startWith(remotes, plugins); err != nil {
		return err
	}
	for _, app := range apps {
		if err := d.addApp(app); err != nil {
			return err
		}
	}
	for _, s := range streams {
		if err := d.addStream(s); err != nil {
			return err
		}
	}
	for i := range promptRoutines {
		if err := d.addPrompt(i); err != nil {
			return err
		}
	}
	added := slices.Clone(programs)
	for i := range loadHooks {
		added = append(added, executable{fmt.Sprintf("on-job-%d", i+1), countRun, "on: {stream: load, type: job}\nrate: 3600\n"})
	}
	for _, p := range added {
		if err := d.addProgram(p); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) startWith(remoteNames, pluginNames []string) error {
	for _, dir := range []string{"cfg", "src", "tmp"} {
		if err := os.MkdirAll(d.path(dir), 0o755); err != nil {
			return err
		}
	}
	if err := d.configure(remoteNames, pluginNames); err != nil {
		return err
	}
	return d.start(0)
}

const (
	provider = "127-0-0-1"
	model    = "unused"
	modelsAt = "127.0.0.1:9"
)

const settings = "settings:\n  update.auto: false\n  mcp.connect: false\n" +
	"  llm.backend: api\n  llm.api.url: http://" + modelsAt + "/v1\n  llm.api.model: " + model + "\n"

func (d *daemon) configure(remoteNames, pluginNames []string) error {
	if err := d.writeRemotes(remoteNames); err != nil {
		return err
	}
	if err := d.writePlugins(pluginNames); err != nil {
		return err
	}
	var c strings.Builder
	c.WriteString(settings + "remotes:\n")
	for _, remote := range remoteNames {
		fmt.Fprintf(&c, "  %s: {destination: %s, command: autono}\n", remote, remote)
	}
	c.WriteString("mcpServers:\n")
	for _, plugin := range pluginNames {
		fmt.Fprintf(&c, "  %s:\n    command: %s\n    args: [--config, %s, mcp, serve, --read-only]\n", plugin, d.binary, d.config())
	}
	return os.WriteFile(d.config(), []byte(c.String()), 0o644)
}

func (d *daemon) writeRemotes(names []string) error {
	dir := d.path("cfg", "remotes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte("destination: "+name+"\n"), 0o644); err != nil {
			return err
		}
	}
	if !slices.Contains(names, addedLater) {
		return os.RemoveAll(filepath.Join(dir, addedLater+".yaml"))
	}
	return nil
}

func (d *daemon) writePlugins(names []string) error {
	dir := d.path("cfg", "plugins")
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			return err
		}
		source := fmt.Sprintf("command: %s\nargs: [--config, %s, mcp, serve, --read-only]\n", d.binary, d.config())
		if err := os.WriteFile(filepath.Join(dir, name, "plugin.yaml"), []byte(source), 0o644); err != nil {
			return err
		}
	}
	if slices.Contains(names, bigPlugin) {
		if err := writeDependencies(filepath.Join(dir, bigPlugin, "node_modules")); err != nil {
			return err
		}
	}
	if !slices.Contains(names, addedLater) {
		return os.RemoveAll(filepath.Join(dir, addedLater))
	}
	return nil
}

func writeDependencies(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	for i := range itsDependencies {
		in := filepath.Join(dir, fmt.Sprintf("dependency-%d", i+1))
		if err := os.MkdirAll(in, 0o755); err != nil {
			return err
		}
		for j := range filesInEach {
			if err := os.WriteFile(filepath.Join(in, fmt.Sprintf("%d.js", j+1)), nil, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *daemon) addRemote(name string) error {
	there := &daemon{name: d.name + "'s remote " + name, binary: d.binary, home: d.path("remotes", name)}
	if err := there.startWith(nil, nil); err != nil {
		return err
	}
	if name == "busy" {
		beat := fmt.Sprintf(`i=0
while :; do i=$((i+1)); echo "{\"id\":\"b$i\",\"type\":\"beat\"}"; sleep %g; done`, remoteRunEvery.Seconds())
		if err := there.addStream(executable{"beat", beat, "mode: live\nevents:\n  beat: A beat\n"}); err != nil {
			return err
		}
		if err := there.addProgram(executable{"on-beat", "true", "on: {stream: beat, type: beat}\nrate: 3600\n"}); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) addSSH() error {
	return writeScript(d.path("bin", "ssh"), fmt.Sprintf(`while [ "$1" != -- ]; do shift; done
export HOME=%s/$2
shift 3
exec %s --config $HOME/cfg/config.yaml "$@"`, d.path("remotes"), d.binary))
}

func writeScript(path, body string) error {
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

func (d *daemon) addApp(app string) error {
	dir := d.path("src", "app-"+app)
	open := d.path(app + ".open")
	for name, body := range map[string]string{"running": "test -e " + open, "start": "touch " + open, "stop": "rm -f " + open} {
		if err := writeScript(filepath.Join(dir, name), body); err != nil {
			return err
		}
	}
	return d.addFrom("apps", "add", app, filepath.Join(dir, "app.yaml"), "running: ./running\nstart: ./start\nstop: ./stop\n")
}

func (d *daemon) addStream(s executable) error {
	dir := d.path("src", "stream-"+s.name)
	if err := writeScript(filepath.Join(dir, "watch"), s.script); err != nil {
		return err
	}
	return d.addFrom("streams", "add", s.name, filepath.Join(dir, "stream.yaml"), "executable: ./watch\n"+s.yaml)
}

func (d *daemon) addPrompt(i int) error {
	name, needs := routine(i), slices.Compact([]string{plugins[i%len(plugins)], plugins[i/len(plugins)%len(plugins)]})
	prompt := fmt.Sprintf("---\nautonomator.schedule: \"%d %d * * *\"\nautonomator.servers: [%s]\nautonomator.outcome: {done: It is done., nothingToDo: []}\n---\nLook at my %s and tell me what changed.\n",
		i%60, farFromNow, strings.Join(needs, ", "), strings.Join(needs, " and "))
	if err := d.addFrom("automations", "create", name, d.path("src", name+".prompt"), prompt, "--resume"); err != nil {
		return err
	}
	return d.listsTheProvider(name)
}

func (d *daemon) listsTheProvider(name string) error {
	key := "automations." + name + ".llmProviders"
	if err := d.run("settings", "get", key); err != nil {
		return nil
	}
	return d.run("settings", "set", key, provider)
}

func routine(i int) string { return fmt.Sprintf("%s%d", routineName, i+1) }

func (d *daemon) addProgram(p executable) error {
	dir := d.path("src", "program-"+p.name)
	if err := writeScript(filepath.Join(dir, "act"), p.script); err != nil {
		return err
	}
	return d.addFrom("automations", "create", p.name, filepath.Join(dir, "automation.yaml"), "executable: ./act\nwrites: false\n"+p.yaml, "--resume")
}
