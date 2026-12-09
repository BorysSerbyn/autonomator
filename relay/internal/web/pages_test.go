package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/update"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
	pwa "github.com/BorysSerbyn/autonomator/relay/web"
)

type cores struct {
	*relay
	server *Server
	serve  *fakeserve.Serve
	cookie *http.Cookie
}

// newCores is a relay reading homelab (a fake serve), nas (never reached)
// and old (on another protocol).
func newCores(t *testing.T) *cores {
	serve := fakeserve.New()
	serve.Hello.SchedulerAlive = true
	s := &Server{Ping: 20 * time.Millisecond}
	c := &cores{server: s, serve: serve}
	old := fakeserve.New()
	old.Hello.Protocol = 2
	remotes := map[string]config.Remote{"homelab": {Destination: "homelab"}, "nas": {Destination: "nas"}, "old": {Destination: "old"}}
	s.Cores = keeper.New(config.Paths{State: t.TempDir()}, remotes, func(r config.Remote) session.Transport {
		switch r.Destination {
		case "homelab":
			return serve
		case "old":
			return old
		}
		return &fakeserve.Serve{Unreachable: errors.New("connection refused")}
	}, s.Changed)
	s.Cores.FetchDelay = time.Millisecond
	c.relay = newRelay(t, s)
	_, c.cookie = c.signIn("correct horse battery")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Cores.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	c.until(t, func(list []Core) bool {
		home, _ := s.Cores.Core("homelab")
		return list[0].Health == "attention" && len(home.Hooks) == 1 && list[1].Health == "offline" && list[2].Health == "incompatible"
	})
	return c
}

func (c *cores) until(t *testing.T, ok func([]Core) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var list []Core
		for _, k := range c.server.Cores.Cores() {
			list = append(list, view(k))
		}
		if ok(list) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("never: %+v", list)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

var tags = regexp.MustCompile(`<[^>]*>`)

// get is a page's status and its text, without its markup.
func (c *cores) get(t *testing.T, path string) (int, string) {
	t.Helper()
	res := c.do("GET", path, "", c.cookie)
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("%s: cacheable", path)
	}
	return res.StatusCode, html.UnescapeString(strings.Join(strings.Fields(tags.ReplaceAllString(body(res), " ")), " "))
}

func (c *cores) has(t *testing.T, path string, status int, texts ...string) {
	t.Helper()
	code, text := c.get(t, path)
	if code != status {
		t.Errorf("%s: %d", path, code)
	}
	for _, s := range texts {
		if !strings.Contains(text, s) {
			t.Errorf("%s: no %q in %s", path, s, text)
		}
	}
}

// Each core shows its own health, offline rather than error when it can't be
// reached; its routines and hooks show theirs; runs are asked of it.
func TestPages(t *testing.T) {
	c := newCores(t)
	c.has(t, "/", 200, "homelab timesheet: 1 run to catch up", "nas Offline can't be reached: connection refused", "old Incompatible it runs Autonomator 6.1.0, on serve protocol 2")
	c.has(t, "/cores/homelab", 200, "Linux · Autonomator 6.1.0", "Needs attention", "catch up or dismiss from a desktop app",
		"timesheet Prompt · Every hour success", "open-meet Program · On meeting.started")
	c.has(t, "/cores/homelab/routines/timesheet", 200, "Prompt on homelab", "Schedule Every hour",
		"1 run to catch up, Tue 8 Dec 13:00", "success manual", "41 s")
	if last := c.serve.Asked()[len(c.serve.Asked())-1]; last.Command != "runs" || !reflect.DeepEqual(last.Args, map[string]any{"routine": "timesheet", "limit": 20.0}) {
		t.Fatalf("%+v", last)
	}
	c.has(t, "/cores/homelab/hooks/open-meet", 200, "Program on homelab", "Runs On meeting.started", "No runs yet.")
	c.has(t, "/cores/homelab/runs/timesheet/2026-12-08T090000.000000000", 200, "timesheet on homelab", "success", "manual", "Took 41 s", "Output Filed.")
	if last := c.serve.Asked()[len(c.serve.Asked())-1]; last.Command != "runs show" || last.Args["id"] != "timesheet/2026-12-08T090000.000000000" {
		t.Fatalf("%+v", last)
	}
	c.serve.Set(func(s *fakeserve.Serve) { s.Failures["runs show"] = "no such run" })
	c.has(t, "/cores/homelab/runs/x/1", http.StatusNotFound, "no such run")
	c.serve.Set(func(s *fakeserve.Serve) { s.Failures["runs show"] = "its folder can't be read" })
	c.has(t, "/cores/homelab/runs/x/1", http.StatusBadGateway, "its folder can't be read")
	c.has(t, "/cores/nas/runs/x/1", http.StatusServiceUnavailable, "can't be reached")
	c.has(t, "/cores/pi", http.StatusNotFound, "No such core.")
	c.has(t, "/cores/homelab/routines/nope", http.StatusNotFound, "No such routine.")
	c.has(t, "/cores/pi/runs/x/1", http.StatusNotFound, "no such core")

	c.serve.Send(wire.Message{Type: "status", Status: &wire.Status{Health: "error", Summary: "standup failed\nand more", Routines: []wire.RowStatus{}}})
	c.until(t, func(l []Core) bool { return l[0].Health == "error" })
	c.has(t, "/", 200, "homelab standup failed nas")
	c.serve.Send(wire.Message{Type: "scheduler", SchedulerAlive: new(false)})
	c.until(t, func(l []Core) bool { return l[0].Summary == "Its scheduler isn't running" })
}

// The change stream says which core changed, and pings; only while signed in.
func TestChanges(t *testing.T) {
	c := newCores(t)
	srv := httptest.NewServer(c.handler)
	defer srv.Close()
	if res, err := http.Get(srv.URL + "/events"); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("%v %v", res, err)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/events", nil)
	req.AddCookie(c.cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("%v %v", res, err)
	}
	defer func() { _ = res.Body.Close() }()
	lines := bufio.NewScanner(res.Body)
	next := func() (event, data string) {
		for lines.Scan() {
			line := lines.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event = line[7:]
			case strings.HasPrefix(line, "data: "):
				data = line[6:]
			case line == "" && event != "":
				return event, data
			}
		}
		t.Fatal("the stream ended")
		return
	}
	if event, _ := next(); event != "ping" {
		t.Fatal(event)
	}
	c.serve.Send(wire.Message{Type: "status", Status: &wire.Status{Health: "ok", Routines: []wire.RowStatus{}}})
	pings := 0
	for {
		event, data := next()
		if event == "ping" {
			pings++
			continue
		}
		if event == "changed" && data == "homelab" {
			break
		}
	}
	for pings < 2 {
		if event, _ := next(); event == "ping" {
			pings++
		}
	}
	c.do("POST", "/logout", "", c.cookie)
	ended := make(chan struct{})
	go func() {
		for lines.Scan() {
		}
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream outlived its session")
	}
}

var shellList = regexp.MustCompile(`const shell = (\[[^\]]*\])`)

// The sign-in page and the static files need no session, and hold no data;
// the service worker caches only static files.
func TestTheShellIsPublic(t *testing.T) {
	r := newRelay(t, &Server{})
	get := func(path string) string {
		t.Helper()
		res := r.do("GET", path, "", nil)
		if res.StatusCode != 200 || len(res.Cookies()) != 0 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return body(res)
	}
	if b := get("/login"); !strings.Contains(b, `<form class="box" method="post" action="/login">`) || strings.Contains(b, "live.js") || strings.Contains(b, "speculationrules") {
		t.Errorf("%s", b)
	}
	for path, cache := range map[string]string{"/static/style.css?v=" + pwa.Version: "public, max-age=31536000, immutable", "/static/style.css": "no-cache", "/sw.js": "no-cache"} {
		if res := r.do("GET", path, "", nil); res.Header.Get("Cache-Control") != cache {
			t.Errorf("%s: %q", path, res.Header.Get("Cache-Control"))
		}
	}
	var manifest struct {
		StartURL string `json:"start_url"`
		Icons    []struct{ Src string }
	}
	if err := json.Unmarshal([]byte(get("/static/manifest.webmanifest")), &manifest); err != nil || manifest.StartURL != "/" || len(manifest.Icons) != 2 {
		t.Fatalf("%v %+v", err, manifest)
	}
	for _, icon := range manifest.Icons {
		get(icon.Src)
	}
	var shell []string
	m := shellList.FindStringSubmatch(get("/sw.js"))
	if m == nil || json.Unmarshal([]byte(m[1]), &shell) != nil || len(shell) == 0 {
		t.Fatalf("no shell in sw.js: %v", m)
	}
	for _, path := range append(shell, "/static/icons/apple-touch-icon.png") {
		if !strings.HasPrefix(path, "/static/") {
			t.Errorf("the service worker caches %s", path)
		}
		get(path)
	}
}

// Signed-in pages ask for the static files by version, prefetch the pages they
// link to, and listen for changes.
func TestPagesLoadQuickly(t *testing.T) {
	c := newCores(t)
	b := body(c.do("GET", "/cores/homelab", "", c.cookie))
	for _, want := range []string{`href="/static/style.css?v=` + pwa.Version + `"`, `src="/static/live.js?v=` + pwa.Version + `"`,
		`<script type="speculationrules">{"prefetch": [{"where": {"and": [{"href_matches": "/*"}, {"not": {"href_matches": "/logout"}}]}, "eagerness": "moderate"}]}</script>`} {
		if !strings.Contains(b, want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
}

// A newer relay, when one is released, is said on the cores page; nothing else changes.
func TestANewerRelayIsSaid(t *testing.T) {
	c := newCores(t)
	c.has(t, "/", 200, "3 cores")
	if _, text := c.get(t, "/"); strings.Contains(text, "is available") {
		t.Fatalf("an update without a check: %s", text)
	}
	releases := httptest.NewServer(http.RedirectHandler("/o/r/releases/tag/v9.0.0", http.StatusFound))
	defer releases.Close()
	c.server.Updates = &update.Checker{Releases: releases.URL + "/o/r", Current: "6.2.0"}
	if err := c.server.Updates.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.has(t, "/", 200, "autono-relay 9.0.0 is available: install.sh --relay updates it.")
}

// An offline core's page says when it was last seen, and shows its rows as
// last known: no live health, no next run, no ssh command.
// A running routine's dot pulses, and so does its core's; offline, neither does.
func TestARunningRowPulses(t *testing.T) {
	c := newCores(t)
	c.serve.Send(wire.Message{Type: "status", Status: &wire.Status{Health: "ok", Busy: true,
		Routines: []wire.RowStatus{{Name: "timesheet", Enabled: true, Health: "ok", Running: true}}}})
	c.until(t, func(l []Core) bool { return l[0].Running })
	running := `<span class="dot ok running" role="img" aria-label="OK, running">`
	for path, want := range map[string]int{"/": 1, "/cores/homelab": 2, "/cores/homelab/routines/timesheet": 2, "/cores/homelab/hooks/open-meet": 0} {
		if got := strings.Count(body(c.do("GET", path, "", c.cookie)), running); got != want {
			t.Errorf("%s: %d running dots, want %d", path, got, want)
		}
	}
	c.serve.Set(func(s *fakeserve.Serve) { s.Unreachable = errors.New("gone") })
	c.serve.Drop()
	c.until(t, func(l []Core) bool { return l[0].Health == "offline" })
	if b := body(c.do("GET", "/cores/homelab", "", c.cookie)); strings.Contains(b, " running") {
		t.Fatalf("an offline core pulses: %s", b)
	}
}

func TestAnOfflineCoreIsLastKnown(t *testing.T) {
	c := newCores(t)
	c.serve.Set(func(s *fakeserve.Serve) {
		s.Unreachable = errors.New("exit status 255: Permission denied (publickey).; run `ssh -i /state/id_ed25519 homelab true` yourself to see why")
	})
	c.serve.Drop()
	c.until(t, func(l []Core) bool { return l[0].Health == "offline" })
	c.has(t, "/cores/homelab", 200, "Permission denied (publickey).", "Last seen", "What follows is as last known, as of")
	_, page := c.get(t, "/cores/homelab")
	res := c.do("GET", "/cores/homelab", "", c.cookie)
	if b := body(res); strings.Contains(page, "ssh -i") || strings.Contains(b, `class="dot attention"`) || strings.Contains(b, `class="dot ok"`) {
		t.Fatalf("live-looking: %s", b)
	}
	c.has(t, "/cores/homelab/routines/timesheet", 200, "What follows is as last known, as of", "Health Last known")
	if _, text := c.get(t, "/cores/homelab/routines/timesheet"); strings.Contains(text, "Next run") || strings.Contains(text, "to catch up") {
		t.Fatalf("%s", text)
	}
	if b := body(c.do("GET", "/cores/homelab/hooks/open-meet", "", c.cookie)); !strings.Contains(b, `aria-label="Last known"`) || strings.Contains(b, `aria-label="none"`) {
		t.Fatalf("%s", b)
	}
}

// A run's output isn't repeated when it's its reason; /static/ lists nothing.
func TestSmallThings(t *testing.T) {
	c := newCores(t)
	c.serve.Set(func(s *fakeserve.Serve) {
		s.Answers["runs show"] = json.RawMessage(`{"id":"timesheet/1","routine":"timesheet","startedAt":"2026-12-08T09:00:00Z","outcome":"failed","reason":"No sheet.","result":{"text":"No sheet."}}`)
	})
	if _, text := c.get(t, "/cores/homelab/runs/timesheet/1"); strings.Count(text, "No sheet.") != 1 || strings.Contains(text, "Output") {
		t.Fatalf("%s", text)
	}
	for _, path := range []string{"/static/", "/static/icons/"} {
		if res := c.do("GET", path, "", nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
}
