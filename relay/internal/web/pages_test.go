package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/update"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
	pwa "github.com/BorysSerbyn/autonomator/relay/web"
)

type cores struct {
	*relay
	server *Server
	fake   *fakeserve.Serve
	cookie *http.Cookie
}

func newCores(t *testing.T) *cores {
	fake := fakeserve.New()
	s := &Server{Ping: 20 * time.Millisecond}
	c := &cores{server: s, fake: fake}
	old := fakeserve.New()
	old.Hello.Protocol = 2
	remotes := map[string]config.Remote{"homelab": {Destination: "homelab"}, "nas": {Destination: "nas"}, "old": {Destination: "old"}}
	s.Cores = keeper.New(config.Paths{State: t.TempDir()}, remotes, func(r config.Remote) serve.Transport {
		switch r.Destination {
		case "homelab":
			return fake
		case "old":
			return old
		}
		return &fakeserve.Serve{Unreachable: errors.New("connection refused")}
	}, s.Changed)
	s.Cores.Evaluated = s.Evaluated
	s.Cores.Backoff = time.Millisecond
	c.relay = newRelay(t, s)
	_, c.cookie = c.signIn("correct horse battery")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Cores.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	c.until(t, func(list []Core) bool {
		home, _ := s.Cores.Core("homelab")
		return list[0].Health == "attention" && len(home.Hooks) == 2 && list[1].Health == "offline" && list[2].Health == "incompatible"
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

func TestPages(t *testing.T) {
	c := newCores(t)
	c.has(t, "/", 200, "homelab timesheet: 1 run to catch up", "nas Offline can't be reached: connection refused", "old Incompatible it runs Autonomator 6.1.0, on serve protocol 2")
	c.has(t, "/cores/homelab", 200, "Linux · Autonomator 6.1.0", "Needs attention", "autono automations catch-up timesheet",
		"Automations timesheet Routine Prompt · Every hour success", "open-meet Hook Program · When ...")
	c.has(t, "/cores/homelab/automations/timesheet", 200, "Routine · Prompt on homelab", "Schedule Every hour",
		"1 run to catch up, Tue 8 Dec 13:00", "success manual", "41 s")
	if last := c.fake.Asked()[len(c.fake.Asked())-1]; last.Command != "runs" || !reflect.DeepEqual(last.Args, map[string]any{"routine": "timesheet", "limit": 20.0}) {
		t.Fatalf("%+v", last)
	}
	c.has(t, "/cores/homelab/automations/open-meet", 200, "Hook · Program on homelab", "Runs When ...")
	c.has(t, "/cores/homelab/runs/timesheet/2026-12-08T090000.000000000", 200, "timesheet on homelab", "success", "Trigger manual", "Took 41 s", "Output Filed.")
	if last := c.fake.Asked()[len(c.fake.Asked())-1]; last.Command != "runs show" || last.Args["id"] != "timesheet/2026-12-08T090000.000000000" {
		t.Fatalf("%+v", last)
	}
	c.fake.Set(func(s *fakeserve.Serve) { s.Failures["runs show"] = "no such run" })
	c.has(t, "/cores/homelab/runs/x/1", http.StatusNotFound, "no such run")
	c.fake.Set(func(s *fakeserve.Serve) { s.Failures["runs show"] = "its folder can't be read" })
	c.has(t, "/cores/homelab/runs/x/1", http.StatusBadGateway, "its folder can't be read")
	c.has(t, "/cores/nas/runs/x/1", http.StatusServiceUnavailable, "can't be reached")
	c.has(t, "/cores/pi", http.StatusNotFound, "No such core.")
	c.has(t, "/cores/homelab/automations/nope", http.StatusNotFound, "No such automation.")
	for former, now := range map[string]string{"/cores/homelab/routines/timesheet": "/cores/homelab/automations/timesheet",
		"/cores/homelab/hooks/open-meet": "/cores/homelab/automations/open-meet"} {
		if res := c.do("GET", former, "", c.cookie); res.StatusCode != http.StatusFound || res.Header.Get("Location") != now {
			t.Errorf("%s: %d to %q", former, res.StatusCode, res.Header.Get("Location"))
		}
	}
	c.has(t, "/cores/pi/runs/x/1", http.StatusNotFound, "no such core")

	c.fake.Send(wire.Message{Type: "status", Status: &wire.RunStatus{Nodes: []wire.RunStatusNode{{Key: "core",
		Status: wire.RunStatusNodeStatus{Health: "error", Idling: true}, Summary: "standup failed\nand more"}}}})
	c.until(t, func(l []Core) bool { return l[0].Health == "error" })
	c.has(t, "/", 200, "homelab standup failed nas")
	c.fake.Send(wire.Message{Type: "status", Status: &wire.RunStatus{Nodes: []wire.RunStatusNode{{Key: "core",
		Status: wire.RunStatusNodeStatus{Health: "error", Idling: true}, Summary: "the daemon isn't running",
		Problems: []wire.RunStatusReason{{Text: "the daemon isn't running", Fix: "autono login-items start", Health: "error"}}}}}})
	c.until(t, func(l []Core) bool { return l[0].Summary == "the daemon isn't running" })
	c.has(t, "/cores/homelab", 200, "autono login-items start")
}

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
	c.fake.Send(wire.Message{Type: "status", Status: &wire.RunStatus{Nodes: []wire.RunStatusNode{{Key: "core", Status: wire.RunStatusNodeStatus{Health: "ok", Idling: true}}}}})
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
	c.fake.Send(wire.Message{Type: "evaluated"})
	for event, data := next(); event != "evaluated" || data != "homelab"; event, data = next() {
		if event != "ping" {
			t.Fatalf("a change that left the status as it was is told as %s %s", event, data)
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
	c.server.Updates.Auto = true
	c.has(t, "/", 200, "autono-relay 9.0.0 is available: it's installing itself, then restarts.")
	c.server.Updates.Fail(errors.New("releases have the relay only for Linux"))
	c.has(t, "/", 200, "autono-relay 9.0.0 is available: it can't install itself (releases have the relay only for Linux): install.sh --relay updates it, or rebuild the image it runs in.")
}

func TestAnOfflineCoreIsLastKnown(t *testing.T) {
	c := newCores(t)
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Unreachable = errors.New("exit status 255: Permission denied (publickey).; run `ssh -i /state/id_ed25519 homelab true` yourself to see why")
	})
	c.fake.Drop()
	c.until(t, func(l []Core) bool { return l[0].Health == "offline" })
	c.has(t, "/cores/homelab", 200, "Permission denied (publickey).", "Last seen", "What follows is as last known, as of")
	_, page := c.get(t, "/cores/homelab")
	res := c.do("GET", "/cores/homelab", "", c.cookie)
	if b := body(res); strings.Contains(page, "ssh -i") || strings.Contains(b, `class="dot attention"`) || strings.Contains(b, `class="dot ok"`) {
		t.Fatalf("live-looking: %s", b)
	}
	c.has(t, "/cores/homelab/automations/timesheet", 200, "What follows is as last known, as of", "Health Last known")
	if _, text := c.get(t, "/cores/homelab/automations/timesheet"); strings.Contains(text, "Next run") || strings.Contains(text, "to catch up") {
		t.Fatalf("%s", text)
	}
	if b := body(c.do("GET", "/cores/homelab/automations/open-meet", "", c.cookie)); !strings.Contains(b, `aria-label="Last known"`) || strings.Contains(b, `aria-label="none"`) {
		t.Fatalf("%s", b)
	}
}

func TestAPausedRowLooksPaused(t *testing.T) {
	routine := wire.RunStatusShown{Section: "routines", SectionTitle: "Routine", Icon: "routine"}
	hook := wire.RunStatusShown{Section: "hooks", SectionTitle: "Hook", Icon: "hook"}
	core := keeper.Core{Name: "homelab", State: serve.Connected, Hooks: []wire.HookView{
		{RunStatusEntry: wire.RunStatusEntry{Name: "standup", RunStatusShown: routine, Enabled: false, Health: "none", Summary: "Paused"},
			Called: "prompt", When: "At 09:20, Monday through Friday"},
		{RunStatusEntry: wire.RunStatusEntry{Name: "backup", RunStatusShown: routine, Enabled: true, Health: "ok", Summary: "Next: 02:00"},
			Called: "program", When: "At 02:00"},
		{RunStatusEntry: wire.RunStatusEntry{Name: "open-meet", RunStatusShown: hook, Enabled: false, Health: "none", Summary: "Paused"},
			Called: "program", When: "When a meeting starts (from cal)"},
	}}
	list := rows(core)
	if len(list) != 3 || list[0].When != "Paused" || list[1].When != "At 02:00" || list[2].When != "Paused" {
		t.Fatalf("%+v", list)
	}
	if list[0].Href != "/cores/homelab/automations/standup" || list[2].Href != "/cores/homelab/automations/open-meet" ||
		list[2].Called != "Program" || list[0].Shown != "Routine" || list[2].Shown != "Hook" {
		t.Fatalf("%+v", list)
	}
}

func TestGraph(t *testing.T) {
	c := newCores(t)
	if core := body(c.do("GET", "/cores/homelab", "", c.cookie)); !strings.Contains(core, `href="/cores/homelab/graph"`) {
		t.Fatalf("no graph button: %s", core)
	}
	page := body(c.do("GET", "/cores/homelab/graph?hide=remote&show=shared", "", c.cookie))
	if last := c.fake.Asked()[len(c.fake.Asked())-1]; last.Command != "status" ||
		!reflect.DeepEqual(last.Args, map[string]any{"detail": "graph", "hide": []any{"remote"}, "show": []any{"shared"}}) {
		t.Fatalf("%+v", last)
	}
	for _, want := range []string{
		`data-key="automation:timesheet"`, `href="/cores/homelab/automations/timesheet"`, `data-summary="timesheet isn&#39;t trusted (not trusted yet)"`,
		`class="health error"`, `graph.svg?v=` + pwa.Version + `#clock"`, `<path d="M99.1 192L99.1 128" data-from="core" data-to="automation:open-meet"`,
		`href="/cores/homelab/graph?hide=remote&amp;hide=automation&amp;show=shared"`, `href="/cores/homelab/graph?hide=remote" data-in-place>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("no %s in %s", want, page)
		}
	}
	if strings.Contains(page, `data-key="permission:notifications" href=`) {
		t.Error("a node the relay can't show opens something")
	}
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Refuse = func(req serve.Request) string {
			if strings.Contains(fmt.Sprint(req.Args), "plugin") {
				return `"plugin" isn't a group the graph can hide`
			}
			return ""
		}
	})
	if res := c.do("GET", "/cores/homelab/graph?hide=plugin&hide=automation&show=component", "", c.cookie); res.StatusCode != http.StatusSeeOther ||
		res.Header.Get("Location") != "/cores/homelab/graph?hide=automation" {
		t.Errorf("a word the core no longer takes goes to %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Answers["status"] = json.RawMessage(strings.ReplaceAll(string(s.Answers["status"]), `"bolt"`, `"a kind drawn since"`))
	})
	if page := body(c.do("GET", "/cores/homelab/graph", "", c.cookie)); !strings.Contains(page, "#circle\"/></svg>Automation") {
		t.Errorf("an icon the relay has no picture for: %s", page)
	}
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Answers["status"] = json.RawMessage(`{"nodes": [{"key": "core", "status": {"health": "error", "idling": true},
			"problems": [{"text": "the daemon isn't running", "fix": "login-items start", "health": "error"}]}]}`)
	})
	c.has(t, "/cores/homelab/graph", 200, "homelab didn't send its graph.", "the daemon isn't running", "login-items start")
	c.fake.Set(func(s *fakeserve.Serve) { s.Failures["status"] = "serve doesn't run status" })
	c.has(t, "/cores/homelab/graph", 200, "homelab didn't send its graph: serve doesn't run status.")
	c.has(t, "/cores/nas/graph", 200, "nas didn't send its graph: the core can't be reached.")
}

func TestControlLoops(t *testing.T) {
	c := newCores(t)
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Answers["status"] = json.RawMessage(`{"nodes": [{"key": "core", "status": {"health": "ok", "idling": true}},
			{"key": "stream:the clock", "name": "the clock", "status": {"health": "ok", "idling": true}, "drawn": {"key": "stream:the clock", "icon": "wave", "title": "Stream", "x": 80, "y": 50,
				"label": "Stream · the clock", "summary": "Next: 02:00", "name": {"lines": ["the clock"], "x": 80, "y": 83}}}],
			"graph": {"width": 200, "height": 180, "iconSize": 44, "views": [{"icon": "graph", "title": "Relies on", "detail": "graph"}, {"icon": "loop", "title": "Control loops", "detail": "loops"}], "legend": [{"icon": "gear", "title": "Internal", "word": "internal", "shown": true}],
			"loops": {"elementSize": 22, "textSize": 11, "lineHeight": 13.5, "nameSize": 12, "key": [{"icon": "eye", "title": "Sensor"}],
				"outside": [{"x": 0, "y": 160, "width": 200, "depth": 16, "words": {"lines": ["outside"], "x": 26, "y": 168}, "hatch": 52}],
				"each": [{"things": ["stream:the clock"], "open": true, "lines": [{"points": [{"x": 30, "y": 160}, {"x": 30, "y": 140}], "arrow": true, "heavy": true},
					{"points": [{"x": 58, "y": 50}, {"x": 30, "y": 99, "bend": [{"x": 30, "y": 50}, {"x": 30, "y": 54}]}]}],
					"elements": [{"key": "read the wakes", "icon": "eye", "title": "Sensor", "x": 30, "y": 110, "label": "Sensor · read the wakes", "summary": "Woken by watch for wakes", "name": {"lines": ["read the", "wakes"], "x": 30, "y": 130}}],
					"end": {"x": 130, "y": 110, "size": 10, "words": {"lines": ["no actuator,", "no verdict"], "x": 130, "y": 126}}}]}}}`)
	})
	page := body(c.do("GET", "/cores/homelab/loops?hide=remote&graph=show%3Dinternal", "", c.cookie))
	if last := c.fake.Asked()[len(c.fake.Asked())-1]; !reflect.DeepEqual(last.Args, map[string]any{"detail": "loops", "hide": []any{"remote"}}) {
		t.Fatalf("%+v", last)
	}
	for _, want := range []string{
		`data-label="Stream · the clock" data-summary="Next: 02:00" data-health="ok"`, `data-label="Sensor · read the wakes" data-summary="Woken by watch for wakes" data-health=""`,
		`<path d="M30 160L30 140" class="heavy arrow"/><path d="M58 50C30 50 30 54 30 99" class=""/>`, `<rect class="hatch" x="52" y="160" width="148"`, `data-key="read the wakes"`, `<text x="30" y="143.5">wakes</text>`, `<text x="130" y="139.5">no verdict</text>`, `#eye"/></svg>Sensor</li>`,
		`href="/cores/homelab/graph?loops=hide%3Dremote&amp;show=internal"`, `href="/cores/homelab/loops?graph=show%3Dinternal&amp;hide=remote&amp;hide=internal"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("no %s in %s", want, page)
		}
	}
	c.fake.Set(func(s *fakeserve.Serve) { s.Failures["status"] = `--detail "loops": one of minimum, tree, all, graph` })
	c.has(t, "/cores/homelab/loops?hide=remote", 200, "homelab runs Autonomator 6.1.0, which can't draw this yet.")
	c.fake.Set(func(s *fakeserve.Serve) { s.Failures["status"] = "serve doesn't run status" })
	c.has(t, "/cores/homelab/loops", 200, "homelab didn't send its graph: serve doesn't run status.")
}

func TestMainLoop(t *testing.T) {
	c := newCores(t)
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Answers["status"] = json.RawMessage(`{"nodes": [], "graph": {"width": 800, "height": 550, "iconSize": 1, "legend": [], "views": [{"icon": "circle", "title": "Main loop", "detail": "main-loop", "drawnForARoom": true}],
			"mainLoop": {"asked": {"width": 800, "height": 40}, "foot": 50, "views": [], "says": "Two rings", "height": [550], "tints": [], "bands": [], "arrows": [], "shapes": [],
				"light": {"x": 1, "y": 1, "radius": 1, "opacity": [0], "does": ""}, "pace": {"takes": 1, "ramp": 1, "starts": 1, "smooths": 1, "longest": 1, "fades": 1, "pulses": 1, "dims": 1}, "tones": {}, "veil": 1, "outline": 1, "tip": {"corners": [], "outline": 1}}}}`)
	})
	page := body(c.do("GET", "/cores/homelab/main-loop", "", nil, "Cookie", "room=800x40; "+c.cookie.Name+"="+c.cookie.Value))
	if last := c.fake.Asked()[len(c.fake.Asked())-1].Args; !reflect.DeepEqual(last, map[string]any{"detail": "main-loop", "width": 800.0, "height": 40.0}) {
		t.Errorf("the page asks for %+v", last)
	}
	for _, want := range []string{`data-core="/cores/homelab"`, `"says":"Two rings"`, `"status":{"colour":"`} {
		if !strings.Contains(page, want) {
			t.Errorf("no %s in %s", want, page)
		}
	}
	c.has(t, "/cores/nas/light", 200, `"colour":"red"`, `"pulses":false`, "Offline")
}

func TestEvaluators(t *testing.T) {
	c := newCores(t)
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Answers["status"] = json.RawMessage(`{"nodes": [], "graph": {"width": 200, "height": 180, "legend": [], "views": [{"icon": "graph", "title": "Relies on", "detail": "graph"}, {"icon": "sliders", "title": "Evaluators", "detail": "evaluators"}],
			"followed": {"asked": {"graph": "status", "width": 800, "height": 600}, "title": "What's followed", "graphs": [], "lines": [], "changes": {"title": "", "latest": "", "each": []}, "marks": [
				{"key": "automation:standup: status", "kind": "status", "x": 1, "y": 1, "width": 9, "height": 9, "opens": {"action": "show-run", "routine": "standup"}, "does": "Click for its page"},
				{"key": "end of setup", "kind": "end", "x": 1, "y": 1, "width": 9, "height": 9, "opens": {"action": "show-setup"}, "does": "Only in the app"}]}}}`)
	})
	asked := func() map[string]any { return c.fake.Asked()[len(c.fake.Asked())-1].Args }
	page := body(c.do("GET", "/cores/homelab/evaluators?graph=hide%3Dremote&of=status&open=group+shared&open=status+automation:standup", "", nil, "Cookie", "room=800x600; "+c.cookie.Name+"="+c.cookie.Value))
	if want := (map[string]any{"detail": "evaluators", "graph": "status", "open": []any{"group shared", "status automation:standup"}, "width": 800.0, "height": 600.0}); !reflect.DeepEqual(asked(), want) {
		t.Errorf("the page asks for %+v", asked())
	}
	for _, want := range []string{
		`data-from="/cores/homelab/drawing/evaluators"`, `"hrefs":{"automation:standup: status":"/cores/homelab/automations/standup"}`,
		`href="/cores/homelab/graph?evaluators=of%3Dstatus%26open%3Dgroup%2Bshared%26open%3Dstatus%2Bautomation%253Astandup&amp;hide=remote"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("no %s in %s", want, page)
		}
	}
	if strings.Contains(page, "Only in the app") {
		t.Error("what only opens in the app can be pressed")
	}
	drawing := body(c.do("GET", "/cores/homelab/drawing/evaluators?of=status&change=b&width=390&height=690", "", c.cookie))
	if want := (map[string]any{"detail": "evaluators", "graph": "status", "change": "b", "width": 390.0, "height": 690.0}); !reflect.DeepEqual(asked(), want) || !strings.Contains(drawing, `"key":"automation:standup: status"`) {
		t.Errorf("a drawing asks for %+v and gets %s", asked(), drawing)
	}
	if res := c.do("GET", "/cores/homelab/drawing/evaluators?width=wide&height=1", "", c.cookie); res.StatusCode != http.StatusBadRequest {
		t.Errorf("no room at all is answered with %d", res.StatusCode)
	}
	c.fake.Set(func(s *fakeserve.Serve) { s.Failures["status"] = `unknown argument "width"` })
	c.has(t, "/cores/homelab/evaluators", 200, "homelab runs Autonomator 6.1.0, which can't draw this yet.")
	c.fake.Set(func(s *fakeserve.Serve) { delete(s.Failures, "status") })
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Answers["status"] = json.RawMessage(`{"nodes": [], "graph": {"width": 0, "height": 0, "iconSize": 0, "views": [], "legend": [], "nothing": "There's nothing to draw."}}`)
	})
	if page := body(c.do("GET", "/cores/homelab/evaluators", "", c.cookie)); !strings.Contains(page, "nothing to draw.") || strings.Contains(page, `class="drawing"`) || strings.Contains(page, `class="zoom"`) {
		t.Errorf("with nothing to draw there's something to move and zoom: %s", page)
	}
	c.fake.Set(func(s *fakeserve.Serve) {
		s.Answers["status"] = json.RawMessage(`{"nodes": [], "graph": {"width": 1, "height": 1, "iconSize": 54, "views": [{"icon": "graph", "title": "Relies on", "detail": "graph"}], "legend": []}}`)
	})
	if res := c.do("GET", "/cores/homelab/evaluators?graph=hide%3Dremote", "", c.cookie); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/cores/homelab/graph?hide=remote" {
		t.Errorf("a view that's no longer offered goes to %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if page := body(c.do("GET", "/cores/homelab/graph", "", c.cookie)); strings.Contains(page, `class="switch"`) {
		t.Error("one view has a switch")
	}
}
