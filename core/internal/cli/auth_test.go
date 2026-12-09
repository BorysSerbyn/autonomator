package cli

import (
	"bufio"
	"context"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestSigningInWithoutABrowserPrintsTheAddressAndReadsWhereItEnded(t *testing.T) {
	orig := browser.Open
	opened := false
	browser.Open = func(string) error { opened = true; return nil }
	t.Cleanup(func() { browser.Open = orig })
	var out strings.Builder
	old := product.Server
	product.Server = func() bool { return true }
	t.Cleanup(func() { product.Server = old })
	if _, err := newTerminalUI(&prompt{}, true, false); err == nil {
		t.Error("--browser on a server was taken")
	}
	ui, err := newTerminalUI(&prompt{in: bufio.NewReader(strings.NewReader("http://localhost:1/callback?code=c\n")), out: &out}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ui.SignIn(context.Background(), "tracker", "https://auth.example.com/authorize?state=s")
	if err != nil || got != "http://localhost:1/callback?code=c\n" {
		t.Fatalf("SignIn = %q, %v", got, err)
	}
	if opened || !strings.Contains(out.String(), "https://auth.example.com/authorize?state=s") {
		t.Errorf("opened a browser: %v; printed: %s", opened, out.String())
	}
}
