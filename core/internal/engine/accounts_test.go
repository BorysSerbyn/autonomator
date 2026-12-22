package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const chatServer = "mcpServers:\n  chat:\n    url: https://chat.example/mcp\n    scopes: [search]\n" +
	"    oauthClient: {clientIdKey: chat-client-id, clientSecretKey: chat-client-secret, redirectPort: 8976}\n"

func loadAccounts(t *testing.T, yaml string, store secrets.Store) *App {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := Load(path, store)
	if err != nil {
		t.Fatal(err)
	}
	return withGraph(a)
}

func TestAddAndRemoveAnAccount(t *testing.T) {
	store := secrets.NewMemory()
	a := loadAccounts(t, chatServer, store)
	if err := a.Plugins.AddAccount("chat-work", "chat"); err != nil {
		t.Fatal(err)
	}
	a = loadAccounts(t, mustRead(t, a.Layout.Config()), store)
	acct, _ := a.signIns().Find("chat-work")
	base, _ := a.signIns().Find("chat")
	for _, s := range append(acct.Secrets, base.Secrets...) {
		_ = store.Set(s.Key, "v-"+s.Key)
	}
	_ = store.Set("oauth/chat", "{}")
	_ = store.Set("oauth/chat-work", "{}")

	if _, err := a.Plugins.Remove("chat-work", a.Forgetting()); err != nil {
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
	a = loadAccounts(t, mustRead(t, a.Layout.Config()), store)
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
