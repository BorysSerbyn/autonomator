//go:build unix

package engine

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/providers"
)

func TestTheLimitsSetInTheConfigGoToTheProvidersTheyWereFor(t *testing.T) {
	a := emptyApp(t)
	for name, url := range map[string]string{"anthropic": "https://api.anthropic.com", "work": "https://api.anthropic.com", "ollama": "http://localhost:11434/v1", "claude-code": ""} {
		fields := map[string]string{}
		if url != "" {
			fields["url"] = url
		}
		worked(t, providers.Write(a.Layout.Providers(), name, fields))
	}
	writeFile(t, a.Layout.Config(), "settings:\n    llm.backend: ollama\n    llm.usage-limit: 40\n    llm.budget.window: 2h\n    llm.budget.weekly-usd: 3.5\n")
	a = asIfBefore(t, a, limitsWithTheirProvider)
	if got := mustRead(t, a.Layout.Config()); got != "settings: {}\n" {
		t.Errorf("the config: %s", got)
	}
	if got, want := providerFiles(t, a), map[string]string{
		"anthropic":   "url: https://api.anthropic.com\nbudget-weekly-usd: 3.5\nbudget-window: 2h\n",
		"work":        "url: https://api.anthropic.com\nbudget-weekly-usd: 3.5\nbudget-window: 2h\n",
		"ollama":      "url: http://localhost:11434/v1\n",
		"claude-code": "description: Claude Code on your Claude subscription\nusage-limit: 40\n",
	}; !maps.Equal(got, want) {
		t.Errorf("the files: %q", got)
	}
	if left := a.Layout.leftUnconverted(); len(left) > 0 {
		t.Errorf("left: %q", left)
	}
}

func TestALimitWithNoProviderToGoToIsToldWithHowToSetItAgain(t *testing.T) {
	a := emptyApp(t)
	worked(t, providers.Write(a.Layout.Providers(), "ollama", map[string]string{"url": "http://localhost:11434/v1"}))
	writeFile(t, a.Layout.Config(), "settings:\n    llm.usage-limit: 40\n    llm.budget.weekly-usd: 3.5\n")
	a = asIfBefore(t, a, limitsWithTheirProvider)
	if got := mustRead(t, a.Layout.Config()); got != "settings: {}\n" {
		t.Errorf("the config: %s", got)
	}
	var told []string
	for _, n := range a.graph.notifyTool().notices().Kept() {
		told = append(told, n.Body)
	}
	for _, again := range []string{"`autono providers add claude-code --usage-limit 40`", "`autono providers add anthropic --budget-weekly-usd 3.5`"} {
		if !slices.ContainsFunc(told, func(body string) bool { return strings.Contains(body, again) }) {
			t.Errorf("%s isn't in what's told: %q", again, told)
		}
	}
	if len(told) != 2 || len(a.Layout.leftUnconverted()) > 0 {
		t.Errorf("told %q, left %q", told, a.Layout.leftUnconverted())
	}
}
