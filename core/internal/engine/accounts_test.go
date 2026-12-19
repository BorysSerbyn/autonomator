package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func chatPlugin() pluginapi.Plugin {
	return pluginapi.Plugin{
		Name: "chat", Description: "Chat", Prepare: "1. Make an app", Dependencies: []pluginapi.Dependency{pluginapi.Permission("notifications")},
		External: &pluginapi.ServerSpec{URL: "https://chat.example/mcp", Scopes: []string{"search"},
			OAuthClient: &pluginapi.OAuthClient{ClientIDKey: "chat-client-id", ClientSecretKey: "chat-client-secret", RedirectPort: 8976}},
	}
}

func loadAccounts(t *testing.T, yaml string, store secrets.Store, plugins ...pluginapi.Plugin) *App {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := Load(path, plugins, store)
	if err != nil {
		t.Fatal(err)
	}
	a.OwnState()
	return a
}

func TestAnAccountOfAnInProcessPluginReadsItsOwnSecretAndConfig(t *testing.T) {
	store := secrets.NewMemory()
	_ = store.Set(plugins.SecretKey("notes", "api-key"), "first")
	_ = store.Set(plugins.SecretKey("notes-two", "api-key"), "second")
	var seen []string
	p := pluginapi.Plugin{Name: "notes", InProcess: &pluginapi.InProcess{
		Secrets: []pluginapi.SecretSpec{{Name: "api-key", Prompt: "Token"}},
		Serve: func(h pluginapi.Host) (*sdk.Server, error) {
			var cfg struct {
				Space string `yaml:"space"`
			}
			if err := h.Config(&cfg); err != nil {
				return nil, err
			}
			tok, err := h.Secret("api-key")
			seen = append(seen, cfg.Space+"="+tok)
			return sdk.NewServer(&sdk.Implementation{Name: "notes"}, nil), err
		},
	}}
	cfg := "plugins:\n  notes:\n    space: home\n  notes-three:\n    space: work\naccounts:\n  notes-two:\n    of: notes\n  notes-three:\n    of: notes\n"
	a := loadAccounts(t, cfg, store, p)
	for _, name := range []string{"notes", "notes-two", "notes-three"} {
		s, err := a.Plugins.Connect(context.Background(), name)
		if name == "notes-three" {
			if err == nil {
				t.Fatal("an account with no secret stored connected")
			}
			continue
		}
		if err != nil {
			t.Fatal(name, err)
		}
		_ = s.Close()
	}
	if !slices.Equal(seen, []string{"home=first", "home=second", "work="}) {
		t.Fatalf("sessions saw %v", seen)
	}
	if s, ok := a.SignIns().Find("notes-two"); !ok || s.Secrets[0].Key != plugins.SecretKey("notes-two", "api-key") {
		t.Fatalf("sign-in: %+v", s)
	}
}

func TestAddAndRemoveAnAccount(t *testing.T) {
	store := secrets.NewMemory()
	a := loadAccounts(t, "", store, chatPlugin())
	if err := a.Plugins.AddAccount("chat-work", "chat"); err != nil {
		t.Fatal(err)
	}
	a = loadAccounts(t, mustRead(t, a.Layout.Config()), store, chatPlugin())
	acct, _ := a.SignIns().Find("chat-work")
	base, _ := a.SignIns().Find("chat")
	for _, s := range append(acct.Secrets, base.Secrets...) {
		_ = store.Set(s.Key, "v-"+s.Key)
	}
	_ = store.Set("oauth/chat", "{}")
	_ = store.Set("oauth/chat-work", "{}")

	if _, _, err := a.Plugins.Remove("chat-work", a.Forgetting()); err != nil {
		t.Fatal(err)
	}
	for _, s := range acct.Secrets {
		if _, err := store.Get(s.Key); err == nil {
			t.Errorf("the account's %s is still stored", s.Key)
		}
	}
	if _, err := store.Get("oauth/chat-work"); err == nil {
		t.Error("the account's tokens are still stored")
	}
	for _, k := range []string{base.Secrets[0].Key, base.Secrets[1].Key, "oauth/chat"} {
		if _, err := store.Get(k); err != nil {
			t.Errorf("removing the account forgot chat's %s", k)
		}
	}
	a = loadAccounts(t, mustRead(t, a.Layout.Config()), store, chatPlugin())
	if p, _ := a.Plugins.Find("chat-work"); p.AccountOf != "" {
		t.Fatal("still an account")
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
