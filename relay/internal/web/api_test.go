package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/contracttest"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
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
		return list[0].Health == "attention" && list[1].Health == "offline" && list[2].Health == "incompatible"
	})
	return c
}

func (c *cores) get(t *testing.T, path string, v any) int {
	t.Helper()
	res := c.do("GET", path, "", c.cookie)
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("%s: cacheable", path)
	}
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return res.StatusCode
}

func (c *cores) until(t *testing.T, ok func([]Core) bool) []Core {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var list []Core
		c.get(t, "/api/cores", &list)
		if ok(list) {
			return list
		}
		if time.Now().After(deadline) {
			t.Fatalf("never: %+v", list)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Each core shows its own health, offline rather than error when it can't
// be reached, its summaries one line.
func TestCores(t *testing.T) {
	c := newCores(t)
	list := c.until(t, func([]Core) bool { return true })
	home, nas, old := list[0], list[1], list[2]
	if home.Name != "homelab" || home.State != "connected" || home.Summary != "" && strings.Contains(home.Summary, "\n") ||
		len(home.Reasons) != 1 || !home.Reasons[0].Gaps || home.Version != "6.1.0" || home.LastSeen == nil {
		t.Fatalf("%+v", home)
	}
	if nas.State != "unreachable" || nas.Summary != "Offline" || !strings.Contains(nas.Problem, "connection refused") || nas.LastSeen != nil {
		t.Fatalf("%+v", nas)
	}
	if old.State != "incompatible" || !strings.Contains(old.Problem, "serve protocol 2") {
		t.Fatalf("%+v", old)
	}
	c.serve.Send(wire.Message{Type: "status", Status: &wire.Status{Health: "error", Summary: "standup failed\nand more", Routines: []wire.RowStatus{}}})
	list = c.until(t, func(l []Core) bool { return l[0].Health == "error" })
	if list[0].Summary != "standup failed" {
		t.Fatalf("%q", list[0].Summary)
	}
	c.serve.Send(wire.Message{Type: "scheduler", SchedulerAlive: new(false)})
	c.until(t, func(l []Core) bool { return l[0].Health == "error" && l[0].Summary == "Its scheduler isn't running" })
}

func TestRoutinesHooksAndRuns(t *testing.T) {
	c := newCores(t)
	var routines, hooks []Row
	if code := c.get(t, "/api/cores/homelab/routines", &routines); code != 200 || len(routines) != 1 {
		t.Fatalf("%d %+v", code, routines)
	}
	if r := routines[0]; r.Name != "timesheet" || r.ScheduleText != "Every hour" || r.Health != "attention" || r.Gaps != 1 ||
		r.Summary != "1 run to catch up, Tue 8 Dec 13:00" || r.LastRun == nil || r.LastRun.Outcome != "success" {
		t.Fatalf("%+v", r)
	}
	if code := c.get(t, "/api/cores/homelab/hooks", &hooks); code != 200 || len(hooks) != 1 || hooks[0].On.Watcher != "cal" || !hooks[0].Enabled {
		t.Fatalf("%d %+v", code, hooks)
	}
	var page wire.Runs
	if code := c.get(t, "/api/cores/homelab/runs?routine=timesheet&limit=5&before=x", &page); code != 200 || page.Runs[0].Outcome != "success" {
		t.Fatalf("%d %+v", code, page)
	}
	asked := c.serve.Asked()
	if last := asked[len(asked)-1]; last.Command != "runs" || !reflect.DeepEqual(last.Args, map[string]any{"routine": "timesheet", "limit": 5.0, "before": "x"}) {
		t.Fatalf("%+v", last)
	}
	var raw map[string]any
	if code := c.get(t, "/api/cores/homelab/runs/timesheet/2026-12-08T090000.000000000", &raw); code != 200 {
		t.Fatalf("%d %+v", code, raw)
	}
	if result, _ := raw["result"].(map[string]any); result["text"] != "Filed." || len(result) != 1 {
		t.Fatalf("more than the result's text: %+v", raw)
	}
	asked = c.serve.Asked()
	if last := asked[len(asked)-1]; last.Command != "runs show" || last.Args["id"] != "timesheet/2026-12-08T090000.000000000" {
		t.Fatalf("%+v", last)
	}
	var p problem
	c.serve.Set(func(s *fakeserve.Serve) { s.Failures["runs show"] = "no such run" })
	if code := c.get(t, "/api/cores/homelab/runs/x/1", &p); code != http.StatusBadGateway || p.Error != "no such run" {
		t.Fatalf("%d %+v", code, p)
	}
	if code := c.get(t, "/api/cores/nas/runs", &p); code != http.StatusServiceUnavailable {
		t.Fatalf("%d %+v", code, p)
	}
	for _, path := range []string{"/api/cores/pi/routines", "/api/cores/pi/runs", "/api/nothing"} {
		if code := c.get(t, path, &p); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
}

// Events say when a core changes, and ping; only while signed in.
func TestEvents(t *testing.T) {
	c := newCores(t)
	srv := httptest.NewServer(c.handler)
	defer srv.Close()
	if res, err := http.Get(srv.URL + "/api/events"); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("%v %v", res, err)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/events", nil)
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
	if event, data := next(); event != "ping" || data != "{}" {
		t.Fatalf("%s %s", event, data)
	}
	c.serve.Send(wire.Message{Type: "status", Status: &wire.Status{Health: "ok", Summary: "All good", Routines: []wire.RowStatus{}}})
	pings := 0
	for {
		event, data := next()
		if event == "ping" {
			pings++
			continue
		}
		var core Core
		_ = json.Unmarshal([]byte(data), &core)
		if event == "core" && core.Name == "homelab" && core.Health == "ok" && core.Summary == "All good" {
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

// The app's files and the sign-in page need no session, and hold no data.
func TestTheAppIsPublic(t *testing.T) {
	r := newRelay(t, &Server{})
	for _, path := range []string{"/", "/login"} {
		res := r.do("GET", path, "", nil)
		if b := body(res); res.StatusCode != 200 || !strings.Contains(b, "<!DOCTYPE html>") {
			t.Errorf("%s: %d %s", path, res.StatusCode, b)
		}
	}
}

// The API answers as relay/contracts/openapi.json says.
func TestTheAPIMatchesItsContract(t *testing.T) {
	root := contracttest.Load(t, filepath.Join("..", "..", "contracts", "openapi.json"))
	schemas := root["components"].(map[string]any)["schemas"].(map[string]any)
	for name, v := range map[string]any{"Core": Core{}, "Row": Row{}, "Runs": wire.Runs{}, "RunDetail": wire.RunDetail{}, "Error": problem{}, "Credentials": credentials{}} {
		contracttest.Fields(t, name, reflect.TypeOf(v), root, schemas[name].(map[string]any))
	}
}
