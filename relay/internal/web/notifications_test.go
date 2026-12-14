package web

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
)

func TestNotificationTargets(t *testing.T) {
	var mu sync.Mutex
	var clicks []string
	service := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		clicks = append(clicks, r.URL.Path+" "+r.Header.Get("Click"))
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer service.Close()
	paths := config.Paths{State: t.TempDir()}
	p, err := push.New(paths, config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	p.Client = service.Client()
	s := &Server{Push: p, Cores: keeper.New(paths, nil, nil, nil)}
	r := newRelay(t, s)
	_, cookie := r.signIn("correct horse battery")
	form := func(pairs ...string) string {
		v := url.Values{}
		for i := 0; i+1 < len(pairs); i += 2 {
			v.Set(pairs[i], pairs[i+1])
		}
		return v.Encode()
	}
	topic := form("url", service.URL+"/relay-alerts")

	if res := r.do("GET", "/notifications", "", nil); !asksToSignIn(res) {
		t.Fatalf("%d", res.StatusCode)
	}
	if res := r.do("POST", "/notifications/ntfy", topic, nil); !asksToSignIn(res) {
		t.Fatalf("%d", res.StatusCode)
	}
	if res := r.do("POST", "/notifications/ntfy", topic, cookie, "Sec-Fetch-Site", "cross-site"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site: %d", res.StatusCode)
	}
	if list, _ := p.Targets(); len(list) != 0 {
		t.Fatalf("added without a session: %+v", list)
	}

	if b := body(r.do("GET", "/", "", cookie)); !strings.Contains(b, `href="/notifications"`) {
		t.Fatalf("no way there: %s", b)
	}
	res := r.do("GET", "/notifications", "", cookie)
	if b := body(res); res.StatusCode != http.StatusOK || !strings.Contains(b, `data-key="`+p.PublicKey()+`"`) || !strings.Contains(b, "No targets yet.") {
		t.Fatalf("%d %s", res.StatusCode, b)
	}

	if res := r.do("POST", "/notifications/ntfy", topic, cookie); !redirectsTo(res, "/notifications") {
		t.Fatalf("%d %s", res.StatusCode, body(res))
	}
	key, _ := ecdh.P256().GenerateKey(rand.Reader)
	subscription := form("endpoint", service.URL+"/push/phone", "p256dh", base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		"auth", base64.RawURLEncoding.EncodeToString(make([]byte, 16)))
	if res := r.do("POST", "/notifications/web-push", subscription, cookie, "Sec-Fetch-Site", "same-origin"); !redirectsTo(res, "/notifications") {
		t.Fatalf("%d %s", res.StatusCode, body(res))
	}
	res = r.do("POST", "/notifications/ntfy", form("url", "ftp://nope/x"), cookie)
	if b := body(res); res.StatusCode != http.StatusBadRequest || !strings.Contains(b, "isn&#39;t an http or https URL") {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	b := body(r.do("GET", "/notifications", "", cookie))
	if !strings.Contains(b, service.URL+"/relay-alerts") || !strings.Contains(b, "Web Push") {
		t.Fatalf("%s", b)
	}

	res = r.do("POST", "/notifications/test", "", cookie)
	if b := body(res); res.StatusCode != http.StatusOK || !strings.Contains(b, "Sent to 2.") {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	mu.Lock()
	got := strings.Join(clicks, ", ")
	mu.Unlock()
	if !strings.Contains(got, "/relay-alerts http://example.com/notifications") || !strings.Contains(got, "/push/phone ") {
		t.Fatalf("%s", got)
	}

	list, _ := p.Targets()
	for _, target := range list {
		if res := r.do("POST", "/notifications/targets/"+target.ID+"/remove", "", cookie); !redirectsTo(res, "/notifications") {
			t.Fatalf("%d", res.StatusCode)
		}
	}
	if b := body(r.do("POST", "/notifications/test", "", cookie)); !strings.Contains(b, "add a target first") {
		t.Fatalf("%s", b)
	}
}
