//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"

	"go.yaml.in/yaml/v3"
)

func TestTemplatesFromBeforeStreamsInstallAndRun(t *testing.T) {
	root := ok(filepath.Abs(filepath.Join("testdata", "templates-before-streams")))(t)
	swap(t, &product.TemplatesDir, root)
	bin := t.TempDir()
	for _, tool := range []string{"go", "swiftc"} {
		fake := "#!/bin/sh\nwhile [ \"$1\" != -o ]; do shift; done\nprintf '#!/bin/sh\\necho \"args: $*\"\\ncat\\n' > \"$2\"\nchmod +x \"$2\"\n"
		must(t, os.WriteFile(filepath.Join(bin, tool), []byte(fake), 0o755))
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	with := map[string]string{}
	for _, r := range cliJSON[[]engine.TemplateInfo](t, cfg, "templates", "list") {
		if r.WithStream != nil {
			with[r.ID] = r.WithStream.ID
		}
	}
	if with["personal/pr-review-requested"] != "personal/github-reviews" || with["personal/pr-reviewed"] != "personal/github-reviews" {
		t.Fatalf("hooks and the streams they come with: %v", with)
	}
	for _, id := range []string{"personal/pr-review-requested", "personal/pr-reviewed"} {
		mustCLI(t, cfg, "templates", "install", id)
	}
	if stream := cliJSON[engine.StreamView](t, cfg, "streams", "show", "github-reviews"); stream.Mode != "poll" || len(stream.Events) != 2 || len(stream.Hooks) != 2 {
		t.Fatalf("github-reviews: %+v", stream)
	}
	for name, event := range map[string]string{"pr-review-requested": "review.requested", "pr-reviewed": "review.posted"} {
		mustCLI(t, cfg, "hooks", "trust", name, "--yes", "--resume")
		ran := cliJSON[RunOutput](t, cfg, "hooks", "fire", name, "--event-json", `{"id": "r1", "type": "`+event+`"}`)
		if ran.Program == nil || !strings.Contains(ran.Program.Output, `"stream":"github-reviews"`) || !strings.Contains(ran.Program.Output, `"watcher":"github-reviews"`) {
			t.Fatalf("%s's run: %+v", name, ran.Program)
		}
	}
	var trusted struct {
		Routines map[string]map[string]json.RawMessage `json:"routines"`
	}
	if b, err := os.ReadFile(a.Layout.Trust()); err != nil || json.Unmarshal(b, &trusted) != nil ||
		len(trusted.Routines["github-reviews"]["stream"]) < 10 || string(trusted.Routines["github-reviews"]["stream"]) != string(trusted.Routines["github-reviews"]["watcher"]) {
		t.Fatalf("a version from before streams wouldn't find github-reviews trusted: %v %v", err, trusted.Routines["github-reviews"])
	}
	if routines.Platform() != "macos" {
		return
	}
	mustCLI(t, cfg, "templates", "install", "personal/open-meet")
	if on := cliJSON[engine.HookView](t, cfg, "hooks", "show", "open-meet"); on.On.Stream != "meetings" || on.Stream == nil || on.Stream.Mode != "live" {
		t.Fatalf("open-meet: %+v", on)
	}
}

func TestAnInstallFromBeforeStreamsKeepsWorking(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	data := a.Layout.Data()
	put := func(path, body string, mode os.FileMode) string {
		t.Helper()
		p := filepath.Join(data, path)
		must(t, os.MkdirAll(filepath.Dir(p), 0o700))
		must(t, os.WriteFile(p, []byte(body), mode))
		return p
	}
	streamSource := "executable: ./watch\nmode: stream\nsecrets: [{name: token}]\nevents: {meeting.started: A meeting starts}\n"
	put("watchers/cal/watcher.yaml", streamSource, 0o600)
	streamExe := put("watchers/cal/watch", "#!/bin/sh\ntrue\n", 0o700)
	hookSource := "executable: ./act\nwrites: false\non: {watcher: cal, type: meeting.started}\n"
	put("hooks/open/hook.yaml", hookSource, 0o600)
	hookExe := put("hooks/open/act", "#!/bin/sh\ncat\n", 0o700)
	put("watcher-data/cal/seen", "kept\n", 0o600)
	put("watcher-state.json", `{"version": 1, "watchers": {"cal": {"cursor": "c-41", "lastEventAt": "2026-12-01T09:00:00Z"}}}`, 0o600)
	checksum := func(path string) string {
		sum := ok(programs.Checksum(path))(t)
		return sum
	}
	trusted, _ := json.Marshal(map[string]any{"schemaVersion": 1, "routines": map[string]any{
		"cal": map[string]any{"watcher": map[string]any{"executable": checksum(streamExe), "description": programs.ChecksumText(streamSource),
			"writes": false, "secrets": []string{"token"}, "events": map[string]string{"meeting.started": "A meeting starts"}},
			"permissions": []string{}, "trustedAt": time.Now()},
		"open": map[string]any{"program": map[string]any{"executable": checksum(hookExe), "description": programs.ChecksumText(hookSource), "writes": false},
			"trigger": map[string]any{"watcher": "cal", "type": "meeting.started"}, "permissions": []string{}, "trustedAt": time.Now()},
	}})
	put("trust.json", string(trusted), 0o600)
	put("notifications.json", `{"schemaVersion": 1, "notifications": [{"id": "n1", "at": "2026-12-01T09:00:00Z", "kind": "failure", "title": "cal is failing", "watcher": "cal"}]}`, 0o600)
	put("config.yaml", "settings:\n  llm.backend: claude-code\n  watchers.cal.enabled: false\n  hooks.open.enabled: true\n", 0o600)
	must(t, enginetest.Secrets.Set(engine.SecretKey("watcher", "cal", "token"), "s3cret"))
	t.Cleanup(func() { _ = enginetest.Secrets.Delete(engine.SecretKey("watcher", "cal", "token")) })

	if got := cliJSON[settingOut](t, cfg, "settings", "get", "streams.cal.enabled"); got.Value != false {
		t.Fatalf("streams.cal.enabled, before anything else ran: %+v", got)
	}
	listed := cliJSON[[]engine.StreamView](t, cfg, "watchers", "list")
	if len(listed) != 1 || listed[0].Mode != "live" || listed[0].Enabled || !listed[0].Trusted || listed[0].LastEventAt == nil || !listed[0].Program.Secrets[0].Stored {
		t.Fatalf("the stream from before: %+v", listed)
	}
	if got := cliJSON[settingOut](t, cfg, "settings", "get", "watchers.cal.enabled"); got.Key != "streams.cal.enabled" || got.Value != false {
		t.Fatalf("its former key: %+v", got)
	}
	if click := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", "n1"); click.Action != "show-stream" || click.Stream != "cal" {
		t.Fatalf("a notification from before: %+v", click)
	}
	if hook := cliJSON[engine.HookView](t, cfg, "hooks", "show", "open"); hook.On.Stream != "cal" || !hook.Trusted || !hook.Stream.Trusted {
		t.Fatalf("the hook from before: %+v", hook)
	}
	if resumed := cliJSON[StreamChange](t, cfg, "streams", "resume", "cal"); !*resumed.Enabled {
		t.Fatalf("streams resume: %+v", resumed)
	}
	for former, now := range map[string]string{"watchers": "streams", "watcher-data/cal/seen": "stream-data/cal/seen", "watcher-state.json": "stream-state.json"} {
		if _, err := os.Stat(filepath.Join(data, former)); err == nil {
			t.Errorf("%s is still there", former)
		}
		if _, err := os.Stat(filepath.Join(data, now)); err != nil {
			t.Errorf("%s: %v", now, err)
		}
	}
	if b, _ := os.ReadFile(cfg); strings.Contains(string(b), "watchers.") || !strings.Contains(string(b), "streams.cal.enabled: true") {
		t.Fatalf("config:\n%s", b)
	}
	mustCLI(t, cfg, "streams", "delete", "cal")
	if _, err := enginetest.Secrets.Get(engine.SecretKey("watcher", "cal", "token")); err == nil {
		t.Fatal("its secret, under its former key, outlived it")
	}
}

func TestTroubleshootingRollbackMovesStreamSettingsBack(t *testing.T) {
	doc := ok(os.ReadFile(filepath.Join("..", "..", "..", "docs", "Guides", "Troubleshooting.md")))(t)
	step := regexp.MustCompile(`(?m)^\s*(sed -i\.bak .* config\.yaml)$`).FindSubmatch(doc)
	if step == nil {
		t.Fatal("no sed step for config.yaml in Troubleshooting")
	}
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	must(t, os.MkdirAll(filepath.Dir(cfg), 0o700))
	must(t, os.WriteFile(cfg, []byte("settings:\n  streams.cal.enabled: false\n"), 0o600))
	mustCLI(t, cfg, "settings", "set", "update.auto", "false")
	cmd := exec.Command("sh", "-c", string(step[1]))
	cmd.Dir = filepath.Dir(cfg)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", step[1], err, out)
	}
	b := ok(os.ReadFile(cfg))(t)
	var back struct {
		Settings map[string]any `yaml:"settings"`
	}
	if err := yaml.Unmarshal(b, &back); err != nil || back.Settings["watchers.cal.enabled"] != false || back.Settings["streams.cal.enabled"] != nil || back.Settings["update.auto"] != false {
		t.Fatalf("after %s:\n%s", step[1], b)
	}
}

type settingOut struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func TestFormerAndCurrentCopiesBothThere(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg, data := a.Layout.Config(), a.Layout.Data()
	put := func(path, body string, at time.Time) {
		t.Helper()
		p := filepath.Join(data, path)
		must(t, os.MkdirAll(filepath.Dir(p), 0o700))
		must(t, os.WriteFile(p, []byte(body), 0o600))
		must(t, os.Chtimes(p, at, at))
	}
	now := time.Now()
	put("stream-data/cal/seen", "new", now)
	put("watcher-data/cal/seen", "former", now)
	put("watcher-data/mail/seen", "former", now)
	put("stream-state.json", `{"version": 1, "streams": {"cal": {"cursor": "c-1"}}}`, now.Add(-time.Hour))
	put("watcher-state.json", `{"version": 1, "watchers": {"cal": {"cursor": "c-2"}}}`, now)

	out, _ := cli(t, cfg, "doctor", "--local", "--json")
	var doc engine.DoctorOutput
	if err := json.NewDecoder(strings.NewReader(out)).Decode(&doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var left []string
	for _, f := range doc.Findings {
		if f.Area == "data" && f.Warning {
			left = append(left, strings.TrimPrefix(f.Subject, data+string(filepath.Separator)))
		}
	}
	if strings.Join(left, ",") != filepath.Join("watcher-data", "cal") {
		t.Fatalf("left behind: %v", left)
	}
	for path, want := range map[string]string{"stream-data/cal/seen": "new", "stream-data/mail/seen": "former", "watcher-data/cal/seen": "former"} {
		if b, _ := os.ReadFile(filepath.Join(data, path)); string(b) != want {
			t.Errorf("%s: %q, want %q", path, b, want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(data, "stream-state.json")); !strings.Contains(string(b), "c-2") {
		t.Errorf("the state saved last wasn't kept: %s", b)
	}
	if _, err := os.Stat(filepath.Join(data, "watcher-state.json")); err == nil {
		t.Error("watcher-state.json is still there")
	}
}

func TestOutputFromBeforeStreamsReadsAsStreams(t *testing.T) {
	read := func(name string, v any) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", "before-streams", name))
		if err != nil || json.Unmarshal(b, v) != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var hook engine.HookView
	read("hooks-show.json", &hook)
	if hook.On.Stream != "home-key" || hook.Stream == nil || hook.Stream.Mode != "live" || hook.Permissions[0].By[0].Kind != "stream" {
		t.Fatalf("hooks show: %+v %+v", hook, hook.Stream)
	}
	var listed []engine.StreamView
	read("watchers-list.json", &listed)
	if len(listed) != 2 || listed[1].Mode != "live" {
		t.Fatalf("watchers list: %+v", listed)
	}
	var click engine.ClickOutput
	if err := json.Unmarshal([]byte(`{"notification": "n2", "action": "show-watcher", "watcher": "keys"}`), &click); err != nil || click.Action != "show-stream" || click.Stream != "keys" {
		t.Fatalf("%+v %v", click, err)
	}
	if out, _ := json.Marshal(hook); strings.Contains(string(out), `"kind":"watcher"`) || strings.Contains(string(out), `"mode":"stream"`) {
		t.Fatalf("passed on as it came: %s", out)
	}
}
