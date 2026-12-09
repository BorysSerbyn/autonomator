//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func TestTemplatesFromBeforeStreamsInstallAndRun(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("testdata", "templates-before-streams"))
	if err != nil {
		t.Fatal(err)
	}
	old := product.TemplatesDir
	product.TemplatesDir = root
	t.Cleanup(func() { product.TemplatesDir = old })
	bin := t.TempDir()
	for _, tool := range []string{"go", "swiftc"} {
		fake := "#!/bin/sh\nwhile [ \"$1\" != -o ]; do shift; done\nprintf '#!/bin/sh\\necho \"args: $*\"\\ncat\\n' > \"$2\"\nchmod +x \"$2\"\n"
		if err := os.WriteFile(filepath.Join(bin, tool), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()

	rows := cliJSON[[]engine.TemplateInfo](t, cfg, "templates", "list")
	with := map[string]string{}
	for _, r := range rows {
		if r.WithStream != nil {
			with[r.ID] = r.WithStream.ID
		}
	}
	if with["personal/pr-review-requested"] != "personal/github-reviews" || with["personal/open-meet"] != "personal/meetings" {
		t.Fatalf("hooks and the streams they come with: %v", with)
	}
	for _, id := range []string{"personal/pr-review-requested", "personal/pr-reviewed"} {
		if out, err := cli(t, cfg, "templates", "install", id); err != nil {
			t.Fatalf("installing %s: %v %s", id, err, out)
		}
	}
	stream := cliJSON[StreamDetail](t, cfg, "streams", "show", "github-reviews")
	if stream.Mode != "poll" || stream.Interval != "4m" || len(stream.Events) != 2 || len(stream.Hooks) != 2 {
		t.Fatalf("github-reviews: %+v", stream.StreamInfo)
	}
	if out, err := cli(t, cfg, "hooks", "trust", "pr-review-requested", "--yes", "--resume"); err != nil {
		t.Fatalf("turning pr-review-requested on: %v %s", err, out)
	}
	hook := cliJSON[HookDetail](t, cfg, "hooks", "show", "pr-review-requested")
	if hook.On.Stream != "github-reviews" || hook.On.Type != "review.requested" || !hook.Enabled || !hook.Trusted ||
		hook.Stream == nil || !hook.Stream.Trusted {
		t.Fatalf("pr-review-requested: %+v", hook.HookInfo)
	}
	ran := cliJSON[RunOutput](t, cfg, "hooks", "fire", "pr-review-requested", "--event-json", `{"id": "r1", "type": "review.requested"}`)
	if ran.Program == nil || !strings.Contains(ran.Program.Output, "args: notify") ||
		!strings.Contains(ran.Program.Output, `"stream":"github-reviews"`) || !strings.Contains(ran.Program.Output, `"watcher":"github-reviews"`) {
		t.Fatalf("pr-review-requested's run: %+v", ran.Program)
	}

	if runtime.GOOS != "darwin" {
		return
	}
	if out, err := cli(t, cfg, "templates", "install", "personal/open-meet"); err != nil {
		t.Fatalf("installing open-meet: %v %s", err, out)
	}
	if meetings := cliJSON[StreamDetail](t, cfg, "streams", "show", "meetings"); meetings.Mode != "live" || len(meetings.Hooks) != 1 {
		t.Fatalf("meetings: %+v", meetings.StreamInfo)
	}
	if on := cliJSON[HookDetail](t, cfg, "hooks", "show", "open-meet").On; on.Stream != "meetings" || on.Type != "meeting.started" {
		t.Fatalf("open-meet listens to %+v", on)
	}
}

func TestAnInstallFromBeforeStreamsKeepsWorking(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	data := a.Layout.Data()
	put := func(path, body string, mode os.FileMode) string {
		t.Helper()
		p := filepath.Join(data, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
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
		sum, err := programs.Checksum(path)
		if err != nil {
			t.Fatal(err)
		}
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
	if err := enginetest.Secrets.Set(engine.SecretKey("watcher", "cal", "token"), "s3cret"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = enginetest.Secrets.Delete(engine.SecretKey("watcher", "cal", "token")) })

	listed := cliJSON[[]StreamInfo](t, cfg, "watchers", "list")
	if len(listed) != 1 || listed[0].Name != "cal" || listed[0].Mode != "live" || listed[0].Enabled || !listed[0].Trusted ||
		listed[0].LastEventAt == nil || len(listed[0].Secrets) != 1 || !listed[0].Secrets[0].Stored || listed[0].Path != filepath.Join(data, "streams", "cal", "watcher.yaml") {
		t.Fatalf("the stream from before: %+v", listed)
	}
	if got := cliJSON[settingOut](t, cfg, "settings", "get", "streams.cal.enabled"); got.Value != false {
		t.Fatalf("streams.cal.enabled: %+v", got)
	}
	if got := cliJSON[settingOut](t, cfg, "settings", "get", "watchers.cal.enabled"); got.Key != "streams.cal.enabled" || got.Value != false {
		t.Fatalf("its former key: %+v", got)
	}
	if click := cliJSON[ClickOutput](t, cfg, "notifications", "open", "n1"); click.Action != "show-stream" || click.Stream != "cal" {
		t.Fatalf("a notification from before: %+v", click)
	}
	hook := cliJSON[HookDetail](t, cfg, "hooks", "show", "open")
	if hook.On.Stream != "cal" || !hook.Trusted || hook.Stream == nil || !hook.Stream.Trusted {
		t.Fatalf("the hook from before: %+v", hook.HookInfo)
	}
	if resumed := cliJSON[StreamChange](t, cfg, "streams", "resume", "cal"); resumed.Enabled == nil || !*resumed.Enabled {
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
	if out, err := cli(t, cfg, "streams", "delete", "cal"); err != nil {
		t.Fatalf("streams delete: %v %s", err, out)
	}
	if _, err := enginetest.Secrets.Get(engine.SecretKey("watcher", "cal", "token")); err == nil {
		t.Fatal("its secret, under its former key, outlived it")
	}
}

type settingOut struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}
