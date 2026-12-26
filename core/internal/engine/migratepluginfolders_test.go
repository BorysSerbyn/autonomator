//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestThePluginsOfTheConfigFileBecomeFolders(t *testing.T) {
	a := testApp(t)
	for name, source := range map[string]string{"cal": "command: /bin/true\n", "chat": chatServer, "chat-work": "accountOf: chat\n"} {
		addPlugin(t, a, name, source)
	}
	writePrompt(t, a, "agenda", "autonomator.servers: [cal, chat-work, My_Server]\n")
	a.graph.savedAtStop()
	dir := a.Layout.Plugins()
	for _, was := range []string{dir, filepath.Join(a.Layout.State(), "plugins")} {
		if err := os.RemoveAll(was); err != nil {
			t.Fatal(err)
		}
	}
	folder := func(name, source string) {
		writeFile(t, filepath.Join(dir, name, "plugin.yaml"), source)
		writeExe(t, filepath.Join(dir, name), "server", "true\n")
	}
	folder("notes", "description: My notes\ncommand: ./server\n")
	folder("cal", "description: The calendar\ncommand: ./other\n")
	folder("keys", "command: ./server\n")
	folder("dropped", "command: ./server\n")
	writeFile(t, a.Layout.Config(), `# mine
settings:
  llm.usage-limit: 40
mcpServers:
  # what I plan with
  cal:
    command: `+filepath.Join(dir, "cal", "server")+`
    dir: `+filepath.Join(dir, "cal")+`
    env: &env {KEY: "{cal-key}"} # its key
  notes:
    description: My notes
    command: `+filepath.Join(dir, "notes", "server")+`
    dir: `+filepath.Join(dir, "notes")+`
  My_Server:
    command: /bin/true
  no/folder:
    command: /bin/true
  shared:
    command: /bin/true
    env: *env
  bad:
    comand: /bin/true
  # not a permission
  keys:
    command: `+filepath.Join(dir, "keys", "server")+`
    dir: `+filepath.Join(dir, "keys")+`
    env: {KEY: "{k}"}
    permissions: [keyboard]
  chat:
    url: https://chat.example/mcp
    scopes: [search]
    oauthClient: {clientIdKey: chat-client-id, clientSecretKey: chat-client-secret, redirectPort: 8976}
accounts:
  chat-work: {of: chat}
  notes: {of: chat}
`)
	a = asIfBefore(t, a, pluginsInFolders)

	source := func(name string) string { return mustRead(t, Plugins.file(a.Layout, name)) }
	for name, wants := range map[string][]string{
		"cal":       {"# what I plan with", "command: ./server", "# its key", "{cal-key}", "description: The calendar"},
		"notes":     {"description: My notes\ncommand: ./server\n"},
		"My_Server": {"command: /bin/true"},
		"shared":    {"command: /bin/true", "{cal-key}", "dir: /"},
		"chat":      {"chat-client-id"},
		"chat-work": {"accountOf: chat"},
	} {
		for _, want := range wants {
			if !strings.Contains(source(name), want) {
				t.Errorf("%s lacks %q:\n%s", name, want, source(name))
			}
		}
		if p := a.graph.pluginNamed(name); p == nil || p.definedAs() == nil {
			t.Errorf("%s isn't a plugin", name)
		}
	}
	if kept := mustRead(t, Plugins.file(a.Layout, "cal")+".former"); !strings.Contains(kept, "./other") {
		t.Errorf("the plugin.yaml cal had: %q", kept)
	}
	if exists(Plugins.file(a.Layout, "notes") + ".former") {
		t.Error("notes said the same, and was replaced")
	}
	config := mustRead(t, a.Layout.Config())
	for text, stays := range map[string]bool{"# mine": true, "llm.usage-limit: 40": true, "comand": true, "# not a permission": true, "keys/server": true, "chat-work": false, "cal:": false, "notes: {of: chat}": true} {
		if strings.Contains(config, text) != stays {
			t.Errorf("%q in the config file: %v, want %v:\n%s", text, !stays, stays, config)
		}
	}
	if left := a.Layout.LeftAsIs(); len(left) != 4 || !strings.Contains(strings.Join(left, " "), "no/folder") || !strings.Contains(strings.Join(left, " "), "plugin bad") || !strings.Contains(strings.Join(left, " "), "plugin keys") || !strings.Contains(strings.Join(left, " "), "account notes") {
		t.Errorf("what's left: %q", left)
	}
	var trusted []string
	for _, p := range installed[*Plugin](a.graph) {
		if p.trusted.Load() != nil {
			trusted = append(trusted, p.name)
		}
	}
	slices.Sort(trusted)
	if want := []string{"My_Server", "cal", "chat", "chat-work"}; !slices.Equal(trusted, want) {
		t.Errorf("trusted: %v, want what a trusted automation used, %v", trusted, want)
	}

	before := source("cal")
	a = asIfBefore(t, a, pluginsInFolders)
	if source("cal") != before || mustRead(t, a.Layout.Config()) != config {
		t.Errorf("converting again changed something:\n%s\n%s", config, mustRead(t, a.Layout.Config()))
	}
}
