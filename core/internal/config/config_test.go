package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheSectionsOfTheConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for what, c := range map[string]struct {
		body, wrong string
		former      int
	}{
		"nothing":                  {"", "", 0},
		"settings alone":           {"settings:\n  llm.backend: claude-code\n", "", 0},
		"sections that moved out":  {"mcpServers:\n  local: {command: /x, anything: 1}\naccounts: 3\nremotes:\n", "", 3},
		"a section that never was": {"mcpServer:\n  local: {command: /x}\n", `no section "mcpServer"`, 0},
	} {
		if err := os.WriteFile(path, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		former, err := Former(path, os.ReadFile)
		if c.wrong == "" && err != nil || c.wrong != "" && (err == nil || !strings.Contains(err.Error(), c.wrong)) || len(former) != c.former {
			t.Errorf("%s: %v %v", what, former, err)
		}
	}
}
