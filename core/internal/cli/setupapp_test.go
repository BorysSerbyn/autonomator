//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
)

func TestSetupSwitchesModelAPIs(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv(cliEnv, "1")
	script := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte("#!/bin/sh\n" + text + "\n")} }
	local := api.KnownAPI{Name: "On this machine", Server: "modelserver", URL: "http://localhost:1/v1", Model: "built-in",
		Install: "ln -s /bin/sh " + bin + "/modelserver",
		App: fstest.MapFS{"app.yaml": {Data: []byte("running: ./running\nstart: ./start\nstop: ./stop\n")},
			"running": script("true"), "start": script("true"), "stop": script(":")}}
	swap(t, &api.KnownAPIs, []api.KnownAPI{{Name: "Anthropic's API", URL: api.AnthropicURL}, local})
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	enginetest.Set(t, cfg, api.ModelSetting, "claude-sonnet-5-5")
	setup := func(answers, says, url, model, app string) {
		t.Helper()
		out := setupWith(t, cfg, "api\n"+answers, true)
		for key, want := range map[string]string{api.URLSetting: url, api.ModelSetting: model, api.AppSetting: app} {
			if got, _ := cli(t, cfg, "settings", "get", key, "--json"); !strings.Contains(got, `"value": "`+want+`"`) {
				t.Errorf("%q: %s isn't %q: %s", answers, key, want, got)
			}
		}
		if !strings.Contains(out, says) || t.Failed() {
			t.Fatalf("%q doesn't say %q:\n%s", answers, says, out)
		}
	}
	setup("2\nn\n\n", "modelserver isn't installed", api.AnthropicURL, "claude-sonnet-5-5", "")
	setup("2\ny\n\n", "", api.AnthropicURL, "claude-sonnet-5-5", "")
	mustCLI(t, cfg, "apps", "trust", "modelserver", "--yes")
	setup("2\n\n", "built-in", local.URL, local.Model, "modelserver")
	setup("1\n", "no longer kept open", api.AnthropicURL, "", "")
}
