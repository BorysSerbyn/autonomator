package mcp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
)

const testAuthURL = "https://auth.example.com/authorize?client_id=c&state=s1"

func fetch(t *testing.T, signIn func(ln net.Listener, url string) (string, error)) (*auth.AuthorizationResult, error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return loopbackFetcher(ln, func(url string) (string, error) { return signIn(ln, url) })(context.Background(), &auth.AuthorizationArgs{URL: testAuthURL})
}

func TestSignInTakesThePastedRedirectOrCode(t *testing.T) {
	for pasted, want := range map[string]auth.AuthorizationResult{
		"http://localhost:8123/callback?code=c1&state=s2&iss=https%3A%2F%2Fi\n": {Code: "c1", State: "s2", Iss: "https://i"},
		"  c2  ": {Code: "c2", State: "s1"},
	} {
		res, err := fetch(t, func(net.Listener, string) (string, error) { return pasted, nil })
		if err != nil || *res != want {
			t.Errorf("pasted %q: %+v, %v", pasted, res, err)
		}
	}
	if _, err := fetch(t, func(net.Listener, string) (string, error) { return "http://localhost/callback?error=denied", nil }); err == nil {
		t.Error("a pasted redirect without a code signed in")
	}
	boom := errors.New("no terminal")
	if _, err := fetch(t, func(net.Listener, string) (string, error) { return "", boom }); !errors.Is(err, boom) {
		t.Errorf("a failed paste: %v", err)
	}
}

func TestSignInTakesTheLoopbackRedirect(t *testing.T) {
	res, err := fetch(t, func(ln net.Listener, _ string) (string, error) {
		go func() {
			resp, err := http.Get("http://" + ln.Addr().String() + "/callback?code=c3&state=s1")
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
		return "", nil
	})
	if err != nil || res.Code != "c3" || res.State != "s1" {
		t.Errorf("the loopback redirect: %+v, %v", res, err)
	}
}
