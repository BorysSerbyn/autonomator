package cli

import (
	"bufio"
	"context"
	"strings"
	"testing"
)

func TestSigningInWithoutABrowserPrintsTheAddressAndReadsWhereItEnded(t *testing.T) {
	orig := openExternal
	opened := false
	openExternal = func(string) error { opened = true; return nil }
	t.Cleanup(func() { openExternal = orig })
	var out strings.Builder
	ui := &terminalUI{prompt: &prompt{in: bufio.NewReader(strings.NewReader("http://localhost:1/callback?code=c\n")), out: &out}, noBrowser: true}
	got, err := ui.SignIn(context.Background(), "tracker", "https://auth.example.com/authorize?state=s")
	if err != nil || got != "http://localhost:1/callback?code=c\n" {
		t.Fatalf("SignIn = %q, %v", got, err)
	}
	if opened || !strings.Contains(out.String(), "https://auth.example.com/authorize?state=s") {
		t.Errorf("opened a browser: %v; printed: %s", opened, out.String())
	}
}
