package web

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
)

func TestMain(m *testing.M) {
	auth.Cost = auth.Argon2{Time: 1, Memory: 8, Threads: 1}
	os.Exit(m.Run())
}

type relay struct {
	t       *testing.T
	handler http.Handler
	users   string
	log     bytes.Buffer
}

func newRelay(t *testing.T, s *Server) *relay {
	dir := t.TempDir()
	r := &relay{t: t, users: filepath.Join(dir, "users.json")}
	var u auth.Users
	_ = u.SetPassword("me", auth.Admin, "correct horse battery")
	_ = u.Save(r.users)
	s.Users = r.users
	s.Sessions = auth.OpenSessions(filepath.Join(dir, "sessions.json"), s.Users)
	s.Backoff = auth.NewBackoff()
	r.handler = s.Handler()
	log.SetOutput(&r.log)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return r
}

func (r *relay) do(method, path, body string, cookie *http.Cookie, headers ...string) *http.Response {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "192.0.2.7:5000"
	if body != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "RemoteAddr" {
			req.RemoteAddr = headers[i+1]
			continue
		}
		req.Header.Set(headers[i], headers[i+1])
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.handler.ServeHTTP(w, req)
	return w.Result()
}

func (r *relay) signIn(password string, headers ...string) (*http.Response, *http.Cookie) {
	res := r.do("POST", "/login", url.Values{"name": {"me"}, "password": {password}}.Encode(), nil, headers...)
	for _, c := range res.Cookies() {
		if c.Name == CookieName {
			return res, c
		}
	}
	return res, nil
}

func body(res *http.Response) string {
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

// asksToSignIn is whether res is the sign-in page, in place of the page asked for.
func asksToSignIn(res *http.Response) bool {
	return res.StatusCode == http.StatusUnauthorized && strings.Contains(body(res), `action="/login"`)
}

func redirectsTo(res *http.Response, path string) bool {
	return res.StatusCode == http.StatusSeeOther && res.Header.Get("Location") == path
}

// Without a session every page sends to the sign-in, and the change stream
// refuses; a session lasts until signing out or the password changes.
func TestSigningIn(t *testing.T) {
	r := newRelay(t, &Server{})
	for _, path := range []string{"/", "/cores/homelab", "/cores/homelab/runs/a/b", "/nothing"} {
		if res := r.do("GET", path, "", nil); !asksToSignIn(res) {
			t.Fatalf("%s: %d %s", path, res.StatusCode, res.Header.Get("Location"))
		}
	}
	if res := r.do("GET", "/events", "", &http.Cookie{Name: CookieName, Value: "made-up"}); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("%d", res.StatusCode)
	}
	res, cookie := r.signIn("correct horse battery")
	if !redirectsTo(res, "/") || cookie == nil || !cookie.HttpOnly || cookie.Secure || cookie.SameSite != http.SameSiteStrictMode ||
		cookie.MaxAge != 30*24*3600 || cookie.Path != "/" || len(cookie.Value) != 43 {
		t.Fatalf("%d %+v", res.StatusCode, cookie)
	}
	if !strings.Contains(r.log.String(), "me signed in from 192.0.2.7") {
		t.Errorf("log: %s", r.log.String())
	}
	if res := r.do("GET", "/nothing", "", cookie); res.StatusCode != http.StatusNotFound || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("signed in: %d", res.StatusCode)
	}
	if res := r.do("POST", "/logout", "", cookie); !redirectsTo(res, "/login") || res.Cookies()[0].MaxAge >= 0 {
		t.Fatalf("logout %d", res.StatusCode)
	}
	if res := r.do("GET", "/", "", cookie); !asksToSignIn(res) {
		t.Fatalf("after signing out: %d", res.StatusCode)
	}

	_, cookie = r.signIn("correct horse battery")
	var u auth.Users
	_ = u.SetPassword("me", auth.Admin, "another horse battery")
	_ = u.Save(r.users)
	if res := r.do("GET", "/", "", cookie); !asksToSignIn(res) {
		t.Fatalf("after the password changed: %d", res.StatusCode)
	}
	res, cookie = r.signIn("correct horse battery")
	if b := body(res); res.StatusCode != http.StatusUnauthorized || cookie != nil || !strings.Contains(b, "Wrong name or password.") || !strings.Contains(b, `value="me"`) {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
}

// A POST from another site is refused; from the relay's own pages, or from
// no browser, it isn't.
func TestCrossSitePostsAreRefused(t *testing.T) {
	r := newRelay(t, &Server{})
	for _, headers := range [][]string{{"Sec-Fetch-Site", "cross-site"}, {"Origin", "https://evil.example"}} {
		if res, cookie := r.signIn("correct horse battery", headers...); res.StatusCode != http.StatusForbidden || cookie != nil {
			t.Errorf("%v: %d", headers, res.StatusCode)
		}
		if res := r.do("POST", "/logout", "", nil, headers...); res.StatusCode != http.StatusForbidden {
			t.Errorf("%v: logout %d", headers, res.StatusCode)
		}
	}
	for _, headers := range [][]string{{"Sec-Fetch-Site", "same-origin"}, {"Origin", "http://example.com"}, nil} {
		if res, _ := r.signIn("correct horse battery", headers...); !redirectsTo(res, "/") {
			t.Errorf("%v: %d", headers, res.StatusCode)
		}
	}
}

// The cookie is Secure over HTTPS: a proxy on a loopback address says so,
// and which address the sign-in came from; no one else can.
func TestBehindAProxy(t *testing.T) {
	r := newRelay(t, &Server{})
	_, cookie := r.signIn("correct horse battery", "RemoteAddr", "127.0.0.1:4000", "X-Forwarded-Proto", "https", "X-Forwarded-For", "10.0.0.1, 198.51.100.9")
	if cookie == nil || !cookie.Secure || !strings.Contains(r.log.String(), "from 198.51.100.9") {
		t.Fatalf("%+v %s", cookie, r.log.String())
	}
	_, cookie = r.signIn("correct horse battery", "X-Forwarded-Proto", "https", "X-Forwarded-For", "198.51.100.9")
	if cookie == nil || cookie.Secure || !strings.Contains(r.log.String(), "from 192.0.2.7") {
		t.Fatalf("trusted a remote proxy: %+v", cookie)
	}
}

// Behind Docker, the proxy is the bridge's gateway: trusted once in proxies,
// each client then has its own address, so its failures slow only it.
func TestAProxyOnDockersNetwork(t *testing.T) {
	r := newRelay(t, &Server{Proxies: []netip.Prefix{netip.MustParsePrefix("172.16.0.0/12")}})
	via := func(client string) []string {
		return []string{"RemoteAddr", "172.17.0.1:4000", "X-Forwarded-Proto", "https", "X-Forwarded-For", client}
	}
	for range 5 {
		r.signIn("wrong horse battery", via("198.51.100.66")...)
	}
	if !strings.Contains(r.log.String(), `sign-in failed for "me" from 198.51.100.66`) {
		t.Fatalf("%s", r.log.String())
	}
	res, cookie := r.signIn("correct horse battery", via("198.51.100.9")...)
	if res.StatusCode != http.StatusSeeOther || cookie == nil || !cookie.Secure || !strings.Contains(r.log.String(), "me signed in from 198.51.100.9") {
		t.Fatalf("another client was slowed, or not Secure: %d %+v", res.StatusCode, cookie)
	}
	if res, _ := r.signIn("correct horse battery", via("198.51.100.66")...); res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("the failing client: %d", res.StatusCode)
	}
	// Loopback isn't trusted once proxies say otherwise.
	if _, cookie := r.signIn("correct horse battery", "RemoteAddr", "127.0.0.1:4000", "X-Forwarded-Proto", "https"); cookie == nil || cookie.Secure {
		t.Fatalf("%+v", cookie)
	}
}

// After 5 failed sign-ins in a row from an address, it waits, even for the
// right password; each failure is logged with its address.
func TestFailedSignInsAreSlowed(t *testing.T) {
	r := newRelay(t, &Server{})
	for i := range 5 {
		if res, _ := r.signIn("wrong horse battery"); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%d: %d", i, res.StatusCode)
		}
	}
	if n := strings.Count(r.log.String(), `sign-in failed for "me" from 192.0.2.7`); n != 5 {
		t.Fatalf("%d logged: %s", n, r.log.String())
	}
	res, cookie := r.signIn("correct horse battery")
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") != "1" || cookie != nil || !strings.Contains(body(res), "try again later") {
		t.Fatalf("%d %q", res.StatusCode, res.Header.Get("Retry-After"))
	}
	if res, _ := r.signIn("correct horse battery", "RemoteAddr", "203.0.113.5:1"); !redirectsTo(res, "/") {
		t.Fatalf("another address: %d %s", res.StatusCode, body(res))
	}
}
