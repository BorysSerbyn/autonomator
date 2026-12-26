package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func installedAs(t *testing.T, server bool) {
	t.Helper()
	old := product.Server
	product.Server = func() bool { return server }
	t.Cleanup(func() { product.Server = old })
}

func TestAServerKeepsSecretsInItsFileAndLoginItemsAreTheDaemon(t *testing.T) {
	installedAs(t, true)
	config := filepath.Join(t.TempDir(), "config.yaml")
	if got := SecretStore(config); got != secrets.InFile(filepath.Join(filepath.Dir(config), "secrets.json")) {
		t.Fatalf("a server's store is %#v", got)
	}
	if labels := LoginItemLabels(); labels["ui"] != "" || labels["daemon"] == "" {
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

func TestADesktopKeepsTheSecretsOfEachConfigFileApart(t *testing.T) {
	installedAs(t, false)
	def := ok(config.DefaultPath())(t)
	if SecretStore(def) != secrets.Default(product.KeychainService()) {
		t.Error("the default config file's secrets moved")
	}
	here := ok(filepath.Abs("config.yaml"))(t)
	if SecretStore("config.yaml") != SecretStore(here) {
		t.Error("one config file has two stores, by how it's named")
	}
	if other := filepath.Join(t.TempDir(), "config.yaml"); SecretStore(other) == SecretStore(def) || SecretStore(other) == SecretStore(here) {
		t.Error("two config files share their secrets")
	}
	o := NewCommandsOwn(LayoutOf(def), SecretStore(def))
	if got := o.pluginsOf(configured{SecretsApart: true}).Secrets; got != secrets.Default(product.KeychainService()+" "+def) {
		t.Errorf("a command whose environment has another usual path than the daemon's keeps secrets in %+v", got)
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
	if len(got) != 2 || got[0].Fix.String() != "chmod 700 '"+a.Layout.Data()+"'" || got[1].Fix.String() != "chmod 600 '"+a.Layout.secretsFile()+"'" {
		t.Fatalf("problems: %+v", got)
	}

	installedAs(t, false)
	if got := a.SecretsProblems(); len(got) != 0 {
		t.Errorf("a desktop's problems: %v", got)
	}
}
