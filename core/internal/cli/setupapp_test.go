//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
)

func TestSetupAddsModelAPIsSideBySide(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv(cliEnv, "1")
	script := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte("#!/bin/sh\n" + text + "\n")} }
	local := api.KnownAPI{Name: "On this machine", Connection: "here", Server: "modelserver", URL: "http://localhost:1/v1", Model: "built-in",
		Install: "ln -s /bin/sh " + bin + "/modelserver",
		App: fstest.MapFS{"app.yaml": {Data: []byte("running: ./running\nstart: ./start\nstop: ./stop\n")},
			"running": script("true"), "start": script("true"), "stop": script(":")}}
	swap(t, &api.KnownAPIs, []api.KnownAPI{{Name: "Anthropic's API", Connection: "anthropic", URL: api.AnthropicURL}, local})
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	setup := func(answers, says, backend string, added ...string) {
		t.Helper()
		out := setupWith(t, cfg, answers, true)
		var there []string
		for _, p := range cliJSON[[]views.ProviderView](t, cfg, "providers", "list") {
			there = append(there, p.Name)
		}
		if got := cliJSON[settingOut](t, cfg, "settings", "get", "llm.backend"); !strings.Contains(out, says) || got.Value != backend || !slices.Equal(there, added) {
			t.Fatalf("%q: on %v, with %q, or it doesn't say %q:\n%s", answers, got.Value, there, says, out)
		}
	}
	setup("anthropic\n\n", "API key", "anthropic", "anthropic")
	mustCLI(t, cfg, "settings", "set", "providers.anthropic.model", "claude-sonnet-5-5")
	setup("here\nn\n\n", "modelserver isn't installed", "anthropic", "anthropic")
	setup("here\ny\n\n", "", "anthropic", "anthropic")
	mustCLI(t, cfg, "apps", "trust", "modelserver", "--yes")
	setup("here\n\n\n", "built-in", "here", "anthropic", "here")
	setup("anthropic\n", "no longer kept open", "anthropic", "anthropic", "here")
	setup("here\n\n", "built-in", "here", "anthropic", "here")
	for key, want := range map[string]string{"providers.anthropic.url": api.AnthropicURL, "providers.anthropic.model": "claude-sonnet-5-5",
		"providers.here.url": local.URL, "providers.here.model": local.Model, "providers.here.app": "modelserver"} {
		if got := cliJSON[settingOut](t, cfg, "settings", "get", key); got.Value != want {
			t.Errorf("%s: %v, want %s", key, got.Value, want)
		}
	}
	mustCLI(t, cfg, "settings", "set", "providers.here.url", "http://localhost:2/v1")
	setup("here\n\n", "3. here         On this machine\n", "here", "anthropic", "here")
}
