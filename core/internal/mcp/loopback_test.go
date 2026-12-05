package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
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
		"  c2  ":   {Code: "c2", State: "s1"},
		"ab:cd#ef": {Code: "ab:cd#ef", State: "s1"},
	} {
		res, err := fetch(t, func(net.Listener, string) (string, error) { return pasted, nil })
		if err != nil || *res != want {
			t.Errorf("pasted %q: %+v, %v", pasted, res, err)
		}
	}
	if _, err := fetch(t, func(net.Listener, string) (string, error) {
		return "http://localhost/callback?error=access_denied&error_description=The+user+said+no", nil
	}); err == nil || err.Error() != "sign-in failed: access_denied The user said no" {
		t.Errorf("a pasted redirect with an error: %v", err)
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

func oauthProvider(t *testing.T) string {
	t.Helper()
	srv := sdk.NewServer(&sdk.Implementation{Name: "t"}, nil)
	mcpHandler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	var base string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		js := func(status int, v map[string]any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp":
			js(200, map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}})
		case "/.well-known/oauth-authorization-server":
			js(200, map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
				"registration_endpoint": base + "/register", "response_types_supported": []string{"code"},
				"code_challenge_methods_supported": []string{"S256"}})
		case "/register":
			js(201, map[string]any{"client_id": "cid", "redirect_uris": []string{"http://127.0.0.1/callback"}})
		case "/token":
			js(200, map[string]any{"access_token": "tok", "token_type": "Bearer", "refresh_token": "r", "expires_in": 3600})
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			mcpHandler.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	base = ts.URL
	return base + "/mcp"
}

func TestSigningInWithAPastedRedirectChecksItsState(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state func(authURL string) string
		ok    bool
	}{
		{"its own state", func(authURL string) string { u, _ := url.Parse(authURL); return u.Query().Get("state") }, true},
		{"another state", func(string) string { return "forged" }, false},
	} {
		store := secrets.NewMemory()
		c := &Connector{Name: "test", Servers: map[string]pluginapi.ServerSpec{"t": {URL: oauthProvider(t)}}, Secrets: store}
		err := c.Login(context.Background(), "t", func(authURL string) (string, error) {
			return "http://127.0.0.1:1/callback?code=c&state=" + url.QueryEscape(tc.state(authURL)), nil
		})
		signedIn, _ := c.SignedIn("t")
		if (err == nil) != tc.ok || signedIn != tc.ok || (err != nil && !strings.Contains(err.Error(), "state mismatch")) {
			t.Errorf("%s: Login = %v, signed in %v", tc.name, err, signedIn)
		}
	}
}
