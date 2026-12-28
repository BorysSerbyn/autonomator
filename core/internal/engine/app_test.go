package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func loadWith(t *testing.T, yaml string) *App {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return withGraph(NewApp(LayoutOf(path), secrets.NewMemory()))
}

func TestAConfigFileWithAKeyThisVersionDoesntKnowStillLoads(t *testing.T) {
	a := loadWith(t, "update:\n  auto: true\nsettings:\n  history.max-runs: 200\n")
	if ps := verdictNow(a.graph.config()).Problems; len(ps) != 1 || !strings.Contains(ps[0].What.String(), `no section "update"`) {
		t.Fatalf("want the unknown key on the config, got %+v", ps)
	}
	if vals, err := a.settingsRead(); err != nil || vals.Int("history.max-runs") != 200 {
		t.Fatalf("the settings beside the unknown key: %d %v", vals.Int("history.max-runs"), err)
	}
	writeFile(t, a.Layout.Config(), "settings: [\n")
	if err := a.graph.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	if vals, err := a.settingsRead(); err == nil || vals.Int("history.max-runs") != 10000 {
		t.Fatalf("an unreadable file's settings are their defaults, and say why: %d %v", vals.Int("history.max-runs"), err)
	}
}

func TestASettingWithABadValueFallsBackAndTheConfigAloneSaysSo(t *testing.T) {
	a := loadWith(t, "settings:\n  history.max-runs: abc\n  history.retention-days: 5\n")
	vals, err := a.settingsRead()
	if err == nil || vals.Int("history.max-runs") != 10000 || vals.Int("history.retention-days") != 5 {
		t.Fatalf("a bad value falls back to its default alone: %v %v %v", vals.Value("history.max-runs"), vals.Value("history.retention-days"), err)
	}
	if ps := verdictNow(a.graph.config()).Problems; len(ps) != 1 || !strings.Contains(ps[0].What.String(), "history.max-runs") {
		t.Fatalf("want the bad value on the config, got %+v", ps)
	}
	if err := ranNamed(a, "prune the history of what's gone"); err != nil {
		t.Fatalf("pruning repeats the config's problem: %v", err)
	}
}
