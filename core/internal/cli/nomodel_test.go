//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// On backend none, nothing that runs on a model is added, installed or run,
// each saying why; setup and doctor ask for no backend, and templates offer
// only what runs without one.
func TestNoModelBackendCommands(t *testing.T) {
	tdir := t.TempDir()
	put := func(path, body string, mode os.FileMode) {
		p := filepath.Join(tdir, path)
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	put("personal/digest.prompt", "---\nautomator.outcome: {done: It went., nothingToDo: []}\n---\nDigest.\n", 0o600)
	put("personal/cleaner/template.yaml", "description: Cleans up\n", 0o600)
	put("personal/cleaner/program.yaml", "executable: ./clean\nwrites: true\n", 0o600)
	put("personal/cleaner/clean", "#!/bin/sh\ntrue\n", 0o755)
	put("personal/brief/template.yaml", "description: Briefs me\n", 0o600)
	put("personal/brief/hook.prompt", "---\nautomator.on: {watcher: cal, type: meeting.started}\nautomator.outcome: {done: Briefed, nothingToDo: []}\n---\nBrief me.\n", 0o600)
	old := product.TemplatesDir
	product.TemplatesDir = tdir
	t.Cleanup(func() { product.TemplatesDir = old })

	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	if _, err := cli(t, cfg, "settings", "set", "llm.backend", "none"); err != nil {
		t.Fatal(err)
	}
	const why = "no model backend (llm.backend is none)"
	prompt := hookFiles(t, "brief.prompt", "---\nautomator.on: {watcher: cal, type: meeting.started}\nautomator.outcome: {done: Briefed, nothingToDo: []}\n---\nBrief me.\n", "", "")
	for what, args := range map[string][]string{
		"routines create":         {"routines", "create", "digest", "--source", "---\nautomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n"},
		"hooks add with a prompt": {"hooks", "add", "brief", "--from", prompt},
		"templates install":       {"templates", "install", "personal/digest"},
		"a prompt hook template":  {"templates", "install", "personal/brief"},
		"run":                     {"run", "standup", "--dry-run"},
		"start":                   {"start", "standup"},
	} {
		if out, err := cli(t, cfg, args...); err == nil || !strings.Contains(err.Error()+out, why) {
			t.Errorf("%s: %v %s", what, err, out)
		}
	}
	if out, _ := cli(t, cfg, "routines", "check", "standup"); !strings.Contains(out, why) {
		t.Errorf("routines check: %s", out)
	}
	if out, _ := cli(t, cfg, "doctor"); strings.Contains(out, "sign in") || strings.Contains(out, "API key") {
		t.Errorf("doctor asks for a backend: %s", out)
	}
	setup, err := a.Setup()
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range setup.Steps {
		if st.Step == engine.StepBackend && (!st.Done || st.SignIn != "") {
			t.Errorf("setup asks for a backend: %+v", st)
		}
	}

	out, _ := cli(t, cfg, "templates", "list", "--json")
	var rows []engine.TemplateInfo
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 1 || rows[0].ID != "personal/cleaner" {
		t.Fatalf("templates list: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "templates", "install", "personal/cleaner"); err != nil {
		t.Fatalf("a program template: %v %s", err, out)
	}

	if _, err := cli(t, cfg, "settings", "set", "llm.backend", "claude-code"); err != nil {
		t.Fatal(err)
	}
	if out, err := cli(t, cfg, "run", "standup", "--dry-run"); err != nil && strings.Contains(err.Error()+out, why) {
		t.Fatalf("a backend set later doesn't turn routines on: %v %s", err, out)
	}
}
