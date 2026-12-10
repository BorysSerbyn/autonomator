//go:build unix

package cli

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"

	"go.yaml.in/yaml/v3"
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
	if want := declaredHere(t, root); !maps.Equal(with, want) || len(want) < 2 {
		t.Fatalf("hooks and the streams they come with: %v, want %v", with, want)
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
	for name, event := range map[string]string{"pr-review-requested": "review.requested", "pr-reviewed": "review.posted"} {
		if out, err := cli(t, cfg, "hooks", "trust", name, "--yes", "--resume"); err != nil {
			t.Fatalf("turning %s on: %v %s", name, err, out)
		}
		hook := cliJSON[HookDetail](t, cfg, "hooks", "show", name)
		if hook.On.Stream != "github-reviews" || hook.On.Type != event || !hook.Enabled || !hook.Trusted ||
			hook.Stream == nil || !hook.Stream.Trusted {
			t.Fatalf("%s: %+v", name, hook.HookInfo)
		}
		ran := cliJSON[RunOutput](t, cfg, "hooks", "fire", name, "--event-json", `{"id": "r1", "type": "`+event+`"}`)
		if ran.Program == nil || !strings.Contains(ran.Program.Output, "args: notify") ||
			!strings.Contains(ran.Program.Output, `"stream":"github-reviews"`) || !strings.Contains(ran.Program.Output, `"watcher":"github-reviews"`) {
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

	if _, ok := with["personal/open-meet"]; !ok {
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

	if got := cliJSON[settingOut](t, cfg, "settings", "get", "streams.cal.enabled"); got.Value != false {
		t.Fatalf("streams.cal.enabled, before anything else ran: %+v", got)
	}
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

func TestTroubleshootingRollbackMovesStreamSettingsBack(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "Guides", "Troubleshooting.md"))
	if err != nil {
		t.Fatal(err)
	}
	step := regexp.MustCompile(`(?m)^\s*(sed -i\.bak .* config\.yaml)$`).FindSubmatch(doc)
	if step == nil {
		t.Fatal("no sed step for config.yaml in Troubleshooting")
	}
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("settings:\n  streams.cal.enabled: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := cli(t, cfg, "settings", "set", "update.auto", "false"); err != nil {
		t.Fatalf("settings set: %v %s", err, out)
	}
	cmd := exec.Command("sh", "-c", string(step[1]))
	cmd.Dir = filepath.Dir(cfg)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", step[1], err, out)
	}
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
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
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	put("stream-data/cal/seen", "new", now)
	put("watcher-data/cal/seen", "former", now)
	put("watcher-data/mail/seen", "former", now)
	put("stream-state.json", `{"version": 1, "streams": {"cal": {"cursor": "c-1"}}}`, now.Add(-time.Hour))
	put("watcher-state.json", `{"version": 1, "watchers": {"cal": {"cursor": "c-2"}}}`, now)

	out, _ := cli(t, cfg, "doctor", "--local", "--json")
	var doc DoctorOutput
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
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var hook HookDetail
	read("hooks-show.json", &hook)
	if hook.On.Stream != "home-key" || hook.Stream == nil || hook.Stream.Name != "home-key" || hook.Stream.Mode != "live" ||
		len(hook.Permissions) == 0 || hook.Permissions[0].By[0].Kind != "stream" || hook.Stream.Permissions[0].By[0].Kind != "stream" {
		t.Fatalf("hooks show: %+v %+v", hook.HookInfo, hook.Stream)
	}
	var listed []StreamInfo
	read("watchers-list.json", &listed)
	if len(listed) != 2 || listed[1].Mode != "live" {
		t.Fatalf("watchers list: %+v", listed)
	}
	var click ClickOutput
	var use engine.PermissionUse
	for raw, v := range map[string]any{
		`{"notification": "n2", "action": "show-watcher", "watcher": "keys"}`:                               &click,
		`{"kind": "watcher", "name": "keys", "enabled": true, "by": [{"kind": "watcher", "name": "keys"}]}`: &use,
	} {
		if err := json.Unmarshal([]byte(raw), v); err != nil {
			t.Fatal(err)
		}
	}
	if click.Action != "show-stream" || click.Stream != "keys" || use.Kind != "stream" || use.By[0].Kind != "stream" {
		t.Fatalf("%+v %+v", click, use)
	}
	out, _ := json.Marshal(hook)
	if strings.Contains(string(out), `"kind":"watcher"`) || strings.Contains(string(out), `"mode":"stream"`) {
		t.Fatalf("passed on as it came: %s", out)
	}
}

func declaredHere(t *testing.T, root string) map[string]string {
	t.Helper()
	hooksYAML, _ := filepath.Glob(filepath.Join(root, "*", "*", hooks.DescriptionFile))
	want := map[string]string{}
	for _, path := range hooksYAML {
		dir := filepath.Dir(path)
		var tmpl struct {
			Platforms []string `yaml:"platforms"`
		}
		var hook struct {
			On map[string]string `yaml:"on"`
		}
		for file, v := range map[string]any{filepath.Join(dir, "template.yaml"): &tmpl, path: &hook} {
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := yaml.Unmarshal(b, v); err != nil {
				t.Fatalf("%s: %v", file, err)
			}
		}
		if len(tmpl.Platforms) == 0 || slices.Contains(tmpl.Platforms, routines.Platform()) {
			project := filepath.Base(filepath.Dir(dir))
			want[project+"/"+filepath.Base(dir)] = project + "/" + hook.On["watcher"]
		}
	}
	return want
}
