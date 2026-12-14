package push_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/big"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
)

var b64 = base64.RawURLEncoding

type received struct {
	Method, Path string
	Header       http.Header
	Body         []byte
}

type service struct {
	*httptest.Server
	mu       sync.Mutex
	got      []received
	statuses map[string]int
}

func newService(t *testing.T) *service {
	s := &service{statuses: map[string]int{}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.got = append(s.got, received{r.Method, r.URL.Path, r.Header.Clone(), b})
		status := s.statuses[r.URL.Path]
		s.mu.Unlock()
		if status == 0 {
			status = http.StatusCreated
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(s.Close)
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return s
}

func (s *service) received() []received {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.got
	s.got = nil
	return out
}

func (s *service) pusher(t *testing.T, paths config.Paths, cfg config.Config) *push.Pusher {
	t.Helper()
	p, err := push.New(paths, cfg)
	if err != nil {
		t.Fatal(err)
	}
	p.Client, p.Pinger = s.Client(), s.Client()
	return p
}

type browser struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func newBrowser(t *testing.T) browser {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return browser{key, auth}
}

func (b browser) subscribe(t *testing.T, p *push.Pusher, endpoint string) {
	t.Helper()
	if err := p.AddWebPush(endpoint, b64.EncodeToString(b.key.PublicKey().Bytes()), b64.EncodeToString(b.auth), "https://relay.example"); err != nil {
		t.Fatal(err)
	}
}

func (b browser) decrypt(t *testing.T, body []byte) []byte {
	t.Helper()
	salt, size, idLen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	keyID, sealed := body[21:21+idLen], body[21+idLen:]
	if size != 4096 || idLen != 65 {
		t.Fatalf("header: rs %d, idlen %d", size, idLen)
	}
	sender, err := ecdh.P256().NewPublicKey(keyID)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := b.key.ECDH(sender)
	if err != nil {
		t.Fatal(err)
	}
	ikm, _ := hkdf.Key(sha256.New, shared, b.auth, "WebPush: info\x00"+string(b.key.PublicKey().Bytes())+string(keyID), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		t.Fatalf("can't decrypt: %v", err)
	}
	plain = bytes.TrimRight(plain, "\x00")
	if len(plain) == 0 || plain[len(plain)-1] != 2 {
		t.Fatalf("no last-record delimiter: %q", plain)
	}
	return plain[:len(plain)-1]
}

func checkVAPID(t *testing.T, authorization, audience, public string) {
	t.Helper()
	token, key, ok := strings.Cut(strings.TrimPrefix(authorization, "vapid t="), ", k=")
	if !ok || !strings.HasPrefix(authorization, "vapid t=") || key != public {
		t.Fatalf("authorization %q", authorization)
	}
	parts := strings.Split(token, ".")
	raw, _ := b64.DecodeString(key)
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil || len(parts) != 3 {
		t.Fatalf("%v %q", err, token)
	}
	sig, _ := b64.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("the JWT's signature doesn't verify")
	}
	var header, claims map[string]any
	h, _ := b64.DecodeString(parts[0])
	c, _ := b64.DecodeString(parts[1])
	_ = json.Unmarshal(h, &header)
	_ = json.Unmarshal(c, &claims)
	exp, _ := claims["exp"].(float64)
	if header["alg"] != "ES256" || claims["aud"] != audience || claims["sub"] != "https://relay.example" ||
		time.Unix(int64(exp), 0).Before(time.Now()) || time.Unix(int64(exp), 0).After(time.Now().Add(24*time.Hour)) {
		t.Fatalf("%v %v", header, claims)
	}
}

func TestWebPushAndNtfyRequests(t *testing.T) {
	s := newService(t)
	paths := config.Paths{State: t.TempDir()}
	p := s.pusher(t, paths, config.Config{})
	phone := newBrowser(t)
	phone.subscribe(t, p, s.URL+"/push/phone")
	if err := p.AddNtfy(s.URL+"/relay-alerts", "https://relay.example"); err != nil {
		t.Fatal(err)
	}
	m := push.Message{ID: "20261213T080000-0123456789abcdef", Core: "homelab", Title: "homelab: timesheet failed\x1b",
		Body: "It exited 1", Path: "/cores/homelab/runs/timesheet/x", Tags: []string{"homelab", "timesheet"}, Urgent: true}
	if r := p.Send(context.Background(), m); r != (push.Result{Sent: 2}) {
		t.Fatalf("%+v", r)
	}
	got := s.received()
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	web, ntfy := got[0], got[1]
	if web.Path != "/push/phone" {
		web, ntfy = ntfy, web
	}

	if web.Method != "POST" || web.Header.Get("Content-Encoding") != "aes128gcm" || web.Header.Get("TTL") == "" ||
		web.Header.Get("Topic") != m.ID || web.Header.Get("Urgency") != "high" {
		t.Fatalf("web push headers %v", web.Header)
	}
	checkVAPID(t, web.Header.Get("Authorization"), s.URL, p.PublicKey())
	var said map[string]string
	if err := json.Unmarshal(phone.decrypt(t, web.Body), &said); err != nil {
		t.Fatal(err)
	}
	if said["title"] != "homelab: timesheet failed" || said["body"] != "It exited 1" || said["url"] != m.Path || said["tag"] != m.ID {
		t.Fatalf("payload %v", said)
	}

	if ntfy.Method != "POST" || ntfy.Path != "/relay-alerts" || string(ntfy.Body) != "It exited 1" ||
		ntfy.Header.Get("Title") != "homelab: timesheet failed" || ntfy.Header.Get("Click") != "https://relay.example/cores/homelab/runs/timesheet/x" ||
		ntfy.Header.Get("Priority") != "high" || ntfy.Header.Get("Tags") != "homelab,timesheet" {
		t.Fatalf("ntfy %v %q", ntfy.Header, ntfy.Body)
	}

	p.Send(context.Background(), push.Message{ID: "not a topic: too long and spaced", Title: "nas: café ☕"})
	for _, r := range s.received() {
		if r.Path == "/push/phone" {
			if topic := r.Header.Get("Topic"); len(topic) != 32 || r.Header.Get("Urgency") != "normal" {
				t.Errorf("topic %q urgency %q", topic, r.Header.Get("Urgency"))
			}
			continue
		}
		title, err := new(mime.WordDecoder).DecodeHeader(r.Header.Get("Title"))
		if err != nil || title != "nas: café ☕" || string(r.Body) != "nas: café ☕" || r.Header.Get("Priority") != "default" {
			t.Errorf("ntfy %q %v %q", title, err, r.Body)
		}
	}
}

func TestAGoneSubscriptionIsDropped(t *testing.T) {
	s := newService(t)
	p := s.pusher(t, config.Paths{State: t.TempDir()}, config.Config{})
	s.statuses["/push/gone"], s.statuses["/push/expired"], s.statuses["/push/busy"] = http.StatusGone, http.StatusNotFound, http.StatusServiceUnavailable
	for _, endpoint := range []string{"/push/gone", "/push/expired", "/push/busy", "/push/fine"} {
		newBrowser(t).subscribe(t, p, s.URL+endpoint)
	}
	if r := p.Send(context.Background(), push.Message{ID: push.NewID(time.Now()), Title: "x"}); r != (push.Result{Sent: 1, Failed: 1, Dropped: 2}) {
		t.Fatalf("%+v", r)
	}
	list, _ := p.Targets()
	var left []string
	for _, target := range list {
		left = append(left, target.URL[len(s.URL):])
	}
	if strings.Join(left, " ") != "/push/busy /push/fine" {
		t.Fatalf("%v", left)
	}
}

func TestPushOffSendsNothing(t *testing.T) {
	s := newService(t)
	paths := config.Paths{State: t.TempDir()}
	on := s.pusher(t, paths, config.Config{})
	newBrowser(t).subscribe(t, on, s.URL+"/push/phone")
	off := false
	p := s.pusher(t, paths, config.Config{Push: &off, Heartbeat: s.URL + "/heartbeat"})
	if r := p.Send(context.Background(), push.Message{ID: push.NewID(time.Now()), Title: "x"}); r != (push.Result{}) {
		t.Fatalf("%+v", r)
	}
	if _, err := p.Test(context.Background()); !errors.Is(err, push.ErrOff) {
		t.Fatalf("%v", err)
	}
	if got := s.received(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if p.PublicKey() != on.PublicKey() {
		t.Error("the VAPID key changed")
	}
	if info, err := os.Stat(paths.VAPID()); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info, err)
	}
}

func TestTestPushPingsTheHeartbeat(t *testing.T) {
	s := newService(t)
	p := s.pusher(t, config.Paths{State: t.TempDir()}, config.Config{Heartbeat: s.URL + "/heartbeat"})
	if _, err := p.Test(context.Background()); !errors.Is(err, push.ErrNoTargets) {
		t.Fatalf("%v", err)
	}
	if err := p.AddNtfy(s.URL+"/relay-alerts", ""); err != nil {
		t.Fatal(err)
	}
	if r, err := p.Test(context.Background()); err != nil || r.Sent != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	got := s.received()
	if len(got) != 2 || got[0].Path != "/relay-alerts" || got[0].Header.Get("Click") != "" || got[1].Method != "GET" || got[1].Path != "/heartbeat" {
		t.Fatalf("%+v", got)
	}
	s.statuses["/relay-alerts"] = http.StatusInternalServerError
	if r, _ := p.Test(context.Background()); r.Failed != 1 {
		t.Fatalf("%+v", r)
	}
	if got := s.received(); len(got) != 1 {
		t.Fatalf("heartbeat after a failed push: %+v", got)
	}
}

func TestTargets(t *testing.T) {
	p, err := push.New(config.Paths{State: t.TempDir()}, config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"ftp://ntfy.sh/x", "https://ntfy.sh", "https://ntfy.sh/", "ntfy.sh/topic"} {
		if err := p.AddNtfy(bad, ""); err == nil {
			t.Errorf("%q added", bad)
		}
	}
	key, _ := ecdh.P256().GenerateKey(rand.Reader)
	good, auth := b64.EncodeToString(key.PublicKey().Bytes()), b64.EncodeToString(make([]byte, 16))
	for _, bad := range [][3]string{{"http://push.example/x", good, auth}, {"https://push.example/x", "nope", auth}, {"https://push.example/x", good, "c2hvcnQ"}} {
		if err := p.AddWebPush(bad[0], bad[1], bad[2], ""); err == nil {
			t.Errorf("%q added", bad)
		}
	}
	if err := p.AddNtfy("ntfy.example/alerts?auth=tok", ""); err == nil || strings.Contains(err.Error(), "tok") {
		t.Fatalf("%v", err)
	}
	if err := p.AddNtfy("https://me:secret@ntfy.example/alerts?auth=tok", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.AddNtfy("https://me:secret@ntfy.example/alerts?auth=tok", ""); err != nil {
		t.Fatal(err)
	}
	list, _ := p.Targets()
	if len(list) != 1 || list[0].Shown() != "https://ntfy.example/alerts" {
		t.Fatalf("%+v", list)
	}
	for i := 1; i < push.MaxTargets; i++ {
		_ = p.AddNtfy("https://ntfy.example/t"+string(rune('a'+i)), "")
	}
	if err := p.AddNtfy("https://ntfy.example/one-more", ""); !errors.Is(err, push.ErrTooMany) {
		t.Fatalf("%v", err)
	}
	if err := p.Remove(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := p.Targets(); len(list) != push.MaxTargets-1 {
		t.Fatalf("%d", len(list))
	}
}

func TestLoopbackAndLinkLocalAreRefused(t *testing.T) {
	var mu sync.Mutex
	reached := 0
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		reached++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(local.Close)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	p, err := push.New(config.Paths{State: t.TempDir()}, config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	port := local.URL[strings.LastIndex(local.URL, ":"):]
	for _, topic := range []string{local.URL + "/a?auth=secret-token", "http://localhost" + port + "/b", "http://[::1]" + port + "/c",
		"http://169.254.169.254/d", "http://0.0.0.0" + port + "/e", "http://[::ffff:127.0.0.1]" + port + "/f"} {
		if err := p.AddNtfy(topic, ""); err != nil {
			t.Fatal(err)
		}
	}
	newBrowser(t).subscribe(t, p, "https://127.0.0.1"+port+"/push/phone")
	if r := p.Send(context.Background(), push.Message{ID: push.NewID(time.Now()), Title: "x"}); r != (push.Result{Failed: 7}) {
		t.Fatalf("%+v\n%s", r, logged.String())
	}
	if reached != 0 {
		t.Fatalf("reached %d times", reached)
	}
	if strings.Contains(logged.String(), "secret-token") || strings.Count(logged.String(), push.ErrRefused.Error()) != 7 {
		t.Fatalf("%s", logged.String())
	}
}

func TestErrorsShowNeitherTheAnswerNorTheQuery(t *testing.T) {
	refusing := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("the service's own words"))
	}))
	t.Cleanup(refusing.Close)
	gone := httptest.NewTLSServer(http.NotFoundHandler())
	gone.Close()
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	p, err := push.New(config.Paths{State: t.TempDir()}, config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	p.Client = refusing.Client()
	for _, topic := range []string{refusing.URL + "/alerts?auth=secret-token", gone.URL + "/down?auth=secret-token"} {
		if err := p.AddNtfy(topic, ""); err != nil {
			t.Fatal(err)
		}
	}
	if r := p.Send(context.Background(), push.Message{ID: push.NewID(time.Now()), Title: "x"}); r != (push.Result{Failed: 2}) {
		t.Fatalf("%+v", r)
	}
	said := logged.String()
	if strings.Contains(said, "secret-token") || strings.Contains(said, "own words") || !strings.Contains(said, "403 Forbidden") || !strings.Contains(said, gone.URL+"/down") {
		t.Fatalf("%s", said)
	}
}

func TestAWebPushFitsInOneRecord(t *testing.T) {
	s := newService(t)
	p := s.pusher(t, config.Paths{State: t.TempDir()}, config.Config{})
	phone := newBrowser(t)
	phone.subscribe(t, p, s.URL+"/push/phone")
	m := push.Message{ID: push.NewID(time.Now()), Title: strings.Repeat("🔥", 500), Body: strings.Repeat("<😀>", 1000), Path: "/cores/homelab"}
	if r := p.Send(context.Background(), m); r != (push.Result{Sent: 1}) {
		t.Fatalf("%+v", r)
	}
	got := s.received()
	if len(got) != 1 || len(got[0].Body) > 4096 {
		t.Fatalf("%d bytes", len(got[0].Body))
	}
	var said map[string]string
	if err := json.Unmarshal(phone.decrypt(t, got[0].Body), &said); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(said["body"], "…") || !strings.HasPrefix(said["body"], "<😀>") || said["title"] != strings.Repeat("🔥", 199)+"…" || said["url"] != m.Path {
		t.Fatalf("%v", said)
	}
}
