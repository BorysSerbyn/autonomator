package engine

import (
	"context"
	"io"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const chatServer = "url: https://chat.example/mcp\nscopes: [search]\n" +
	"oauthClient: {clientIdKey: chat-client-id, clientSecretKey: chat-client-secret, redirectPort: 8976}\n"

func TestAddAndRemoveAnAccount(t *testing.T) {
	a := testApp(t)
	store := a.Plugins.Secrets
	addPlugin(t, a, "chat", chatServer)
	if _, err := a.addPlugin(context.Background(), pluginAddAct{Name: "chat-work", Source: "accountOf: chat\n"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := a.addPlugin(context.Background(), pluginAddAct{Name: "chat-third", Source: "accountOf: chat-work\n"}, io.Discard); err == nil {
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
