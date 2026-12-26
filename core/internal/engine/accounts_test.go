package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const chatServer = "url: https://chat.example/mcp\nscopes: [search]\n" +
	"oauthClient: {clientIdKey: chat-client-id, clientSecretKey: chat-client-secret, redirectPort: 8976}\n"

func TestAddAndRemoveAnAccount(t *testing.T) {
	a := testApp(t)
	store := a.Plugins.Secrets
	addPlugin(t, a, "chat", chatServer)
	if _, err := a.defineHere(context.Background(), defineAct{Store: Plugins.Name(), Name: "chat-work", Text: "accountOf: chat\n"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := a.defineHere(context.Background(), defineAct{Store: Plugins.Name(), Name: "chat-third", Text: "accountOf: chat-work\n"}, io.Discard); err == nil {
		t.Fatal("an account of an account")
	}
	acct, _ := a.signIns().Find("chat-work")
	base, _ := a.signIns().Find("chat")
	stored := func(key string) bool {
		_, there, err := secrets.Lookup(store, key)
		return there && err == nil
	}
	for _, key := range []string{acct.Secrets[0].Key, acct.Secrets[1].Key, base.Secrets[0].Key, base.Secrets[1].Key, "oauth/chat", "oauth/chat-work"} {
		_ = store.Set(key, "{}")
	}
	remove := func(name string) error {
		_, err := a.deleteHere(context.Background(), deleteAct{Store: Plugins.Name(), Name: name})
		return err
	}
	if remove("chat") == nil {
		t.Fatal("removed a plugin that has an account")
	}
	if err := remove("chat-work"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{acct.Secrets[0].Key, acct.Secrets[1].Key, "oauth/chat-work"} {
		if stored(key) {
			t.Errorf("the account's %s is still stored", key)
		}
	}
	for _, key := range []string{base.Secrets[0].Key, base.Secrets[1].Key, "oauth/chat"} {
		if !stored(key) {
			t.Errorf("removing the account forgot chat's %s", key)
		}
	}
	if err := remove("chat"); err != nil || a.graph.pluginNamed("chat") != nil {
		t.Fatalf("still there: %v", err)
	}
	if stored("oauth/chat") || !stored("chat-client-id") {
		t.Error("removing a plugin forgets its tokens, and keeps the OAuth app I made for it")
	}
}

func TestAnAccountSaysSoOnceItsPluginRunsSomethingElse(t *testing.T) {
	a := testApp(t)
	addPlugin(t, a, "chat", chatServer)
	account := addPlugin(t, a, "chat-work", "accountOf: chat\n")
	says := func(want string) {
		t.Helper()
		told(t, a)
		var said []string
		for _, p := range statustree.VerdictOf(account).Problems {
			said = append(said, p.What.String())
		}
		if all := strings.Join(said, "\n"); want == "" && all != "" || !strings.Contains(all, want) || (want == "") != (a.Plugins.MayRun("chat-work") == nil) {
			t.Fatalf("it says %q, want %q; may it run: %v", all, want, a.Plugins.MayRun("chat-work"))
		}
	}
	says("")
	writeFile(t, Plugins.file(a.Layout, "chat"), strings.Replace(chatServer, "chat.example", "other.example", 1))
	says("chat-work isn't trusted (changed since you trusted it (is an account of a plugin that changed))")
	writeFile(t, Plugins.file(a.Layout, "chat"), chatServer)
	says("")
	if err := os.RemoveAll(filepath.Dir(Plugins.file(a.Layout, "chat"))); err != nil {
		t.Fatal(err)
	}
	says("it's an account of chat, which isn't a plugin here")
}
