package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	const remote = "remotes:\n  nas:\n    destination: me@nas\n"
	for what, c := range map[string]struct {
		body, wrong string
		former      int
	}{
		"settings alone":           {"settings:\n  llm.backend: claude-code\n" + remote, "", 0},
		"a section that moved out": {"mcpServers:\n  local: {command: /x, anything: 1}\naccounts: 3\n" + remote, "", 2},
		"a section that never was": {"mcpServer:\n  local: {command: /x}\n" + remote, `no section "mcpServer"`, 0},
		"a remote's unknown key":   {"remotes:\n  nas: {destination: h, port: 1}\n", "port", 0},
	} {
		if err := os.WriteFile(path, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path, os.ReadFile)
		if c.wrong == "" && (err != nil || cfg.Remotes["nas"].Destination != "me@nas") || c.wrong != "" && (err == nil || !strings.Contains(err.Error(), c.wrong)) {
			t.Errorf("%s: %+v %v", what, cfg, err)
		}
		if len(cfg.Former) != c.former {
			t.Errorf("%s: %v", what, cfg.Former)
		}
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, os.ReadFile); err != nil {
		t.Fatalf("empty config rejected: %v", err)
	}
}

func TestRemotes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("# mine\nremotes:\n  nas:\n    destination: me@nas\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetRemote(path, "homelab", RemoteCore{Destination: "homelab", Command: "~/bin/autono"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, os.ReadFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Remotes["nas"]; got.Destination != "me@nas" || got.Command != product.Command {
		t.Errorf("nas: %+v", got)
	}
	if got := cfg.Remotes["homelab"]; got.Command != "~/bin/autono" {
		t.Errorf("homelab: %+v", got)
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "# mine") {
		t.Errorf("comment lost:\n%s", raw)
	}
	for name, r := range map[string]RemoteCore{
		"a:b": {Destination: "h", Command: "autono"}, "option": {Destination: "-oProxyCommand=evil", Command: "autono"},
		"space": {Destination: "me@host -oProxyCommand=x", Command: "autono"}, "control": {Destination: "me@host\n", Command: "autono"},
	} {
		if err := SetRemote(path, name, r); err == nil {
			t.Errorf("saved %s: %+v", name, r)
		}
	}
	if removed, err := RemoveRemote(path, "nas"); err != nil || !removed {
		t.Fatalf("%v %v", removed, err)
	}
	if err := os.WriteFile(path, []byte("remotes:\n  Bad:\n    destination: h\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(path, os.ReadFile); err == nil || !strings.Contains(err.Error(), "remotes.Bad") || len(cfg.Remotes) != 0 {
		t.Fatalf("loaded a bad name: %v %+v", err, cfg.Remotes)
	}
}
