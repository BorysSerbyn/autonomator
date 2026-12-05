package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func installedAs(t *testing.T, server bool) {
	t.Helper()
	old := product.Server
	product.Server = func() bool { return server }
	t.Cleanup(func() { product.Server = old })
}

func TestAServerKeepsSecretsInItsFileAndLoginItemsAreTheScheduler(t *testing.T) {
	installedAs(t, true)
	config := filepath.Join(t.TempDir(), "config.yaml")
	if got := SecretStore(config); got != secrets.InFile(filepath.Join(filepath.Dir(config), "secrets.json")) {
		t.Fatalf("a server's store is %#v", got)
	}
	if labels := LoginItemLabels(); labels["ui"] != "" || labels["scheduler"] == "" {
		t.Errorf("a server's login items: %v", labels)
	}
	if got := installerArgs(); !slices.Equal(got, []string{"--server"}) {
		t.Errorf("an update of a server runs the installer with %v", got)
	}

	installedAs(t, false)
	if SecretStore(config) == secrets.InFile(filepath.Join(filepath.Dir(config), "secrets.json")) {
		t.Error("a desktop keeps its secrets in a file")
	}
	if labels := LoginItemLabels(); labels["ui"] == "" {
		t.Errorf("a desktop's login items: %v", labels)
	}
	if got := installerArgs(); got != nil {
		t.Errorf("an update of a desktop runs the installer with %v", got)
	}
}

func setupCommands(t *testing.T, a *App) string {
	t.Helper()
	out, err := a.Setup()
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, st := range out.Steps {
		all = append(all, st.Commands...)
	}
	return strings.Join(all, "\n")
}

func TestAServersSetupSignsInWithoutTheBrowserPage(t *testing.T) {
	a := testApp(t)
	installedAs(t, false)
	if cmds := setupCommands(t, a); !strings.Contains(cmds, "auth login local --browser") {
		t.Fatalf("a desktop's setup signs in without --browser:\n%s", cmds)
	}
	installedAs(t, true)
	cmds := setupCommands(t, a)
	if strings.Contains(cmds, "--browser") || !strings.Contains(cmds, "auth login local") {
		t.Errorf("a server's setup:\n%s", cmds)
	}
}

func TestDoctorFindsAServersSecretsOpenToOthers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a server is a Linux install")
	}
	a := testApp(t)
	installedAs(t, true)
	if err := secrets.InFile(a.Layout.secretsFile()).Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(a.Layout.Data(), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := a.SecretsProblems(); len(got) != 0 {
		t.Fatalf("problems with the right permissions: %v", got)
	}
	if err := os.Chmod(a.Layout.Data(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(a.Layout.secretsFile(), 0o644); err != nil {
		t.Fatal(err)
	}
	got := a.SecretsProblems()
	if len(got) != 2 || got[0].Fix != "chmod 700 '"+a.Layout.Data()+"'" || got[1].Fix != "chmod 600 '"+a.Layout.secretsFile()+"'" {
		t.Fatalf("problems: %+v", got)
	}

	installedAs(t, false)
	if got := a.SecretsProblems(); len(got) != 0 {
		t.Errorf("a desktop's problems: %v", got)
	}
}
