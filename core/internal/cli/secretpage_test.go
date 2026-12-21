package cli

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestSecretPage(t *testing.T) {
	pages := make(chan [2]string, 1)
	v, err := secretPage(context.Background(), "the key", func(u string) (func(), error) {
		go func() {
			var got [2]string
			defer func() { pages <- got }()
			res, err := http.Get(u)
			if err != nil {
				return
			}
			b, _ := io.ReadAll(res.Body)
			got[0] = string(b)
			if res, err = http.PostForm(u, url.Values{"value": {"  s3cret \n"}}); err == nil {
				b, _ = io.ReadAll(res.Body)
				got[1] = string(b)
			}
		}()
		return func() {}, nil
	})
	got := <-pages
	page, after := got[0], got[1]
	if err != nil || v != "s3cret" || strings.Contains(after, "s3cret") || !strings.Contains(after, "Received") {
		t.Fatalf("got %q, %v; after submit: %s", v, err, after)
	}
	if !strings.Contains(page, "Enter the key") {
		t.Errorf("page:\n%s", page)
	}
}

func TestSigningInWithoutABrowserPrintsTheAddressAndReadsWhereItEnded(t *testing.T) {
	opened := false
	swap(t, &browser.Open, func(string) error { opened = true; return nil })
	var out strings.Builder
	swap(t, &product.Server, func() bool { return true })
	ui := ok(newTerminalUI(&prompt{in: bufio.NewReader(strings.NewReader("http://localhost:1/callback?code=c\n")), out: &out}, false, false))(t)
	got, err := ui.SignIn(context.Background(), "tracker", "https://auth.example.com/authorize?state=s")
	if err != nil || got != "http://localhost:1/callback?code=c\n" {
		t.Fatalf("SignIn = %q, %v", got, err)
	}
	if opened || !strings.Contains(out.String(), "https://auth.example.com/authorize?state=s") {
		t.Errorf("opened a browser: %v; printed: %s", opened, out.String())
	}
}
