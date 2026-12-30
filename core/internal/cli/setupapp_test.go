//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
)

func TestSetupAddsModelAPIsSideBySide(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	local := installable("ln -s /bin/sh " + bin + "/modelserver")
	local.With = api.Installer{}
	swap(t, &api.KnownAPIs, []api.KnownAPI{{Title: "Anthropic's API", Connection: "anthropic", URL: api.AnthropicURL}, local})
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	setup := func(answers, says string, added ...string) {
		t.Helper()
		out := setupWith(t, cfg, answers, true)
		var there []string
		for _, p := range cliJSON[[]views.ProviderView](t, cfg, "providers", "list") {
			there = append(there, p.Name)
		}
		if !strings.Contains(out, says) || !slices.Equal(there, added) {
			t.Fatalf("%q: with %q, or it doesn't say %q:\n%s", answers, there, says, out)
		}
	}
	setup("anthropic\n\n", "API key", "anthropic")
	mustCLI(t, cfg, "settings", "set", "providers.anthropic.model", "claude-sonnet-5-5")
	setup("here\nn\n\n", "1. Install modelserver", "anthropic")
	setup("here\n\n\n", "Trust its 3 scripts", "anthropic", "here")
	setup("anthropic\n\n", "API key", "anthropic", "here")
	setup("here\n\n", "built-in", "anthropic", "here")
	setup("anthropic-2\n\n", "Anthropic's API", "anthropic", "anthropic-2", "here")
	for key, want := range map[string]string{"providers.anthropic.url": api.AnthropicURL, "providers.anthropic.model": "claude-sonnet-5-5",
		"providers.here.url": local.URL, "providers.here.model": local.Model, "providers.here.app": "modelserver"} {
		if got := cliJSON[settingOut](t, cfg, "settings", "get", key); got.Value != want {
			t.Errorf("%s: %v, want %s", key, got.Value, want)
		}
	}
}
