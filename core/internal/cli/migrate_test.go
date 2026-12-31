//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func earlierInstall(t *testing.T) (cfg string, put func(path, body string, mode os.FileMode) string) {
	t.Helper()
	a := enginetest.Fixture(t, nil, nil)
	must(t, os.RemoveAll(a.Layout.Migrated()))
	data := a.Layout.Data()
	return a.Layout.Config(), func(path, body string, mode os.FileMode) string {
		t.Helper()
		p := filepath.Join(data, path)
		must(t, os.MkdirAll(filepath.Dir(p), 0o700))
		must(t, os.WriteFile(p, []byte(body), mode))
		return p
	}
}

func TestAnInstallFromAnEarlierVersionKeepsWorking(t *testing.T) {
	cfg, puts := earlierInstall(t)
	yesterday := time.Now().AddDate(0, 0, -1)
	dated := strings.NewReplacer("2026-12-01", yesterday.Format(time.DateOnly), "20261201", yesterday.Format("20060102"))
	put := func(path, body string, mode os.FileMode) string {
		return puts(dated.Replace(path), dated.Replace(body), mode)
	}
	data := filepath.Dir(cfg)
	streamSource := "executable: ./watch\nmode: stream\nsecrets: [{name: token}]\nevents: {meeting.started: A meeting starts}\n"
	put("watchers/cal/watcher.yaml", streamSource, 0o600)
	streamExe := put("watchers/cal/watch", "#!/bin/sh\ntrue\n", 0o700)
	hookSource := "executable: ./act\nwrites: false\non:\n  watcher: cal\n  type: meeting.started\n"
	put("hooks/open/hook.yaml", hookSource, 0o600)
	hookExe := put("hooks/open/act", "#!/bin/sh\ncat\n", 0o700)
	put("watcher-data/cal/seen", "kept\n", 0o600)
	put("watcher-state.json", `{"version": 1, "watchers": {"cal": {"cursor": "c-41", "lastEventAt": "2026-12-01T09:00:00Z"}}}`, 0o600)
	checksum := func(path string) string { return ok(programs.Checksum(path))(t) }
	trusted, _ := json.Marshal(map[string]any{"schemaVersion": 1, "routines": map[string]any{
		"cal": map[string]any{"watcher": map[string]any{"executable": checksum(streamExe), "description": programs.ChecksumText(streamSource),
			"writes": false, "secrets": []string{"token"}, "events": map[string]string{"meeting.started": "A meeting starts"}},
			"permissions": []string{}, "trustedAt": time.Now()},
		"open": map[string]any{"program": map[string]any{"executable": checksum(hookExe), "description": programs.ChecksumText(hookSource), "writes": false},
			"trigger": map[string]any{"watcher": "cal", "type": "meeting.started"}, "permissions": []string{}, "trustedAt": time.Now()},
	}})
	put("trust.json", string(trusted), 0o600)
	put("notifications.json", `{"schemaVersion": 1, "notifications": [{"id": "20261201T090000-000000000000000a", "at": "2026-12-01T09:00:00Z", "kind": "failure", "title": "cal is failing", "watcher": "cal"}]}`, 0o600)
	run := put("history/open/2026-12-01T090000.json", `{"id": "open/2026-12-01T090000", "routine": "open", "trigger": "event", "startedAt": "2026-12-01T09:00:00Z",
		"outcome": "success", "hook": true, "events": [{"id": "e1", "type": "meeting.started", "at": "2026-12-01T09:00:00Z", "watcher": "cal"}],
		"result": {"backend": "claude-api", "costUsd": 0.5}}`, 0o600)
	installs := put("template-installs.json", `{"schemaVersion": 1, "installs": {"cal": {"template": "personal/meetings", "kind": "watcher", "hash": "sha256:00", "installed": "sha256:00"}}}`, 0o600)
	red := put("red.json", `["watcher:cal"]`, 0o600)
	status := put("run-status.json", `{"schemaVersion": 1, "updatedAt": "2026-12-01T09:01:00Z", "health": "ok", "hooks": [{"name": "open", "enabled": true,
		"lastRun": {"trigger": "event", "startedAt": "2026-12-01T09:00:00Z", "outcome": "success"}}]}`, 0o600)
	put("config.yaml", "settings:\n  llm.backend: local\n  llm.local.model: qwen3:8b\n  notifications.failures: false\n"+
		"  watchers.cal.enabled: false\n  hooks.open.enabled: true\n", 0o600)
	former := map[string]string{engine.SecretKey("watcher", "cal", "token"): "s3cret", "openai-compat-api-key": "sk-local"}
	for k, v := range former {
		must(t, enginetest.Secrets.Set(k, v))
	}
	t.Cleanup(func() {
		for _, k := range []string{engine.SecretKey("stream", "cal", "token"), api.SecretKey("ollama", api.OllamaURL)} {
			_ = enginetest.Secrets.Delete(k)
		}
	})

	stopDaemon := enginetest.Daemon(t, cfg)
	listed := cliJSON[[]views.StreamView](t, cfg, "streams", "list")
	if len(listed) != 1 || listed[0].Mode != "live" || listed[0].Enabled || !listed[0].Trusted || !listed[0].Program.Secrets[0].Stored {
		t.Fatalf("the stream from before: %+v", listed)
	}
	if hook := cliJSON[views.HookView](t, cfg, "hooks", "show", "open"); hook.On.Stream != "cal" || !hook.Trusted || !rowsCalled(hook.Dependencies, "stream")[0].Stream.Trusted {
		t.Fatalf("the hook from before: %+v", hook)
	}
	told := cliJSON[[]notifications.ListedNotification](t, cfg, "notifications", "list")
	if len(told) != 1 {
		t.Fatalf("the notifications from before: %+v", told)
	}
	if click := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", told[0].ID); click.Action != "show-stream" || click.Stream != "cal" {
		t.Fatalf("a notification from before: %+v", click)
	}
	for key, want := range map[string]any{"providers.ollama.url": api.OllamaURL, "providers.ollama.model": "qwen3:8b",
		"runs.failure-notifications": false} {
		if got := cliJSON[settingOut](t, cfg, "settings", "get", key); got.Value != want {
			t.Errorf("%s: %v, want %v", key, got.Value, want)
		}
	}
	for k := range former {
		if _, err := enginetest.Secrets.Get(k); err == nil {
			t.Errorf("%s is still stored", k)
		}
	}
	for k, want := range map[string]string{engine.SecretKey("stream", "cal", "token"): "s3cret", api.SecretKey("ollama", api.OllamaURL): "sk-local"} {
		if got, _ := enginetest.Secrets.Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	for former, now := range map[string]string{"watchers": "streams/cal/stream.yaml", "watcher-data/cal/seen": "stream-data/cal/seen"} {
		if _, err := os.Stat(filepath.Join(data, former)); err == nil {
			t.Errorf("%s is still there", former)
		}
		if _, err := os.Stat(filepath.Join(data, now)); err != nil {
			t.Errorf("%s: %v", now, err)
		}
	}
	for _, path := range []string{run, red, filepath.Join(data, "trust.json"), cfg} {
		if b, _ := os.ReadFile(path); strings.Contains(string(b), "watcher") || strings.Contains(string(b), "claude-api") || strings.Contains(string(b), "llm.local") {
			t.Errorf("%s still has former names:\n%s", path, b)
		}
	}

	if got := cliJSON[history.Entry](t, cfg, "runs", "show", dated.Replace("open/2026-12-01T090000")); got.Origin != "event" {
		t.Errorf("a run's origin from before: %+v", got)
	}
	for path, former := range map[string]string{run: `"trigger"`, status: `"trigger"`, filepath.Join(data, "trust.json"): `"installations"`} {
		if b, _ := os.ReadFile(path); strings.Contains(string(b), former) {
			t.Errorf("%s still has %s:\n%s", path, former, b)
		}
	}
	for _, path := range []string{status, installs, filepath.Join(data, "watcher-state.json"), filepath.Join(data, "state.json")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", path, err)
		}
	}

	stopDaemon()
	files := map[string]string{}
	for _, path := range []string{run, cfg, filepath.Join(data, "streams", "cal", "stream.yaml")} {
		files[path] = string(ok(os.ReadFile(path))(t))
	}
	kept := func() [2]string {
		return [2]string{string(ok(os.ReadFile(filepath.Join(data, "state", "automations", "open.json")))(t)), string(ok(os.ReadFile(filepath.Join(data, "state", "streams", "cal.json")))(t))}
	}
	if stream := kept()[1]; !strings.Contains(stream, `"template": "personal/meetings"`) || !strings.Contains(stream, `"paused": {}`) {
		t.Errorf("the stream's template and pause: %s", stream)
	}
	was := kept()
	must(t, os.Remove(filepath.Join(data, "migrated")))
	enginetest.Daemon(t, cfg)()
	if now := kept(); now != was {
		t.Errorf("migrating again changed what's known of the two: %s, was %s", now, was)
	}
	for path, was := range files {
		if now := string(ok(os.ReadFile(path))(t)); now != was {
			t.Errorf("migrating again changed %s:\n%s", path, now)
		}
	}
	if got, _ := enginetest.Secrets.Get(engine.SecretKey("stream", "cal", "token")); got != "s3cret" {
		t.Errorf("migrating again lost the stream's secret: %q", got)
	}
}

func TestEarlierAndCurrentCopiesBothThere(t *testing.T) {
	cfg, put := earlierInstall(t)
	data := filepath.Dir(cfg)
	now := time.Now()
	at := func(path, body string, when time.Time) {
		t.Helper()
		must(t, os.Chtimes(put(path, body, 0o600), when, when))
	}
	at("streams/cal/stream.yaml", "executable: ./watch\nmode: live\nevents: {meeting.started: A meeting starts}\n", now)
	must(t, os.WriteFile(filepath.Join(data, "streams/cal/watch"), []byte("#!/bin/sh\ntrue\n"), 0o700))
	at("stream-data/cal/seen", "new", now)
	at("watcher-data/cal/seen", "former", now)
	at("watcher-data/mail/seen", "former", now)
	at("stream-state.json", `{"version": 1, "streams": {"cal": {"cursor": "c-1"}}}`, now.Add(-time.Hour))
	at("watcher-state.json", `{"version": 1, "watchers": {"cal": {"cursor": "c-2"}}}`, now)
	enginetest.Daemon(t, cfg)
	for path, want := range map[string]string{"stream-data/cal/seen": "new", "stream-data/mail/seen": "former", "watcher-data/cal/seen": "former"} {
		if b, _ := os.ReadFile(filepath.Join(data, path)); string(b) != want {
			t.Errorf("%s: %q, want %q", path, b, want)
		}
	}
	if log, err := streams.OpenLog(filepath.Join(data, "seen", "cal")); err != nil || log.Cursor() != "c-2" {
		t.Errorf("the state saved last wasn't kept: it reads from %q, %v", log.Cursor(), err)
	}
}

func TestDataANewerVersionConvertedIsRefusedAndLeftAsItIs(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg, data := a.Layout.Config(), a.Layout.Data()
	enginetest.Daemon(t, cfg)
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "true\n", true)
	enginetest.StopDaemon(cfg)
	exited := func(cmd *exec.Cmd) chan error {
		done := make(chan error, 1)
		go func() {
			done <- cmd.Wait()
			close(done)
		}()
		return done
	}
	daemon := func(up func(status string) bool) (*exec.Cmd, chan error) {
		t.Helper()
		cmd := exec.Command(ok(os.Executable())(t), "--config", cfg, "daemon")
		cmd.Env = append(os.Environ(), cliEnv+"=1")
		must(t, cmd.Start())
		done := exited(cmd)
		t.Cleanup(func() {
			_ = cmd.Process.Kill()
			for range done {
			}
		})
		for deadline := time.Now().Add(10 * time.Second); !up(mustCLI(t, cfg, "status")); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("the daemon never answered as it should: %s", mustCLI(t, cfg, "status"))
			}
		}
		return cmd, done
	}
	_, running := daemon(func(status string) bool { return !strings.Contains(status, "the daemon isn't running") })
	files := func() map[string]string {
		out := map[string]string{}
		must(t, filepath.WalkDir(data, func(path string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || strings.HasSuffix(path, ".lock") {
				return err
			}
			b, err := os.ReadFile(path)
			out[path] = string(b)
			return err
		}))
		return out
	}
	newer := map[string]string{a.Layout.Migrated(): "1000", a.Layout.MigrationLeft(): `{"999": ["a step this version doesn't have"]}`}
	for path, text := range newer {
		must(t, os.WriteFile(path, []byte(text), 0o600))
	}
	enginetest.FilesChanged(t, enginetest.Load(t, cfg))
	select {
	case err := <-running:
		if err == nil {
			t.Fatal("the running daemon stopped as if asked to, so nothing would start it again")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the running daemon went on with data a newer version converted")
	}
	was := files()
	for path, text := range newer {
		if was[path] != text {
			t.Fatalf("the running daemon changed %s to %q", path, was[path])
		}
	}
	const refused = "the data folder was converted by a newer version of Autonomator than this one"
	refusing, done := daemon(func(status string) bool { return strings.Contains(status, refused) })
	if out, _ := cli(t, cfg, "status"); !strings.HasPrefix(out, "✗ core: "+refused) || !strings.Contains(out, "\n  ✗ data folder: "+refused) || strings.Contains(out, "warning") {
		t.Fatalf("status: %q", out)
	}
	if out, _ := cli(t, cfg, "doctor"); !strings.Contains(out, "    ✗ "+refused) || !strings.Contains(out, "fix: run the version that converted it, or a later one") || strings.Contains(out, "warning") {
		t.Fatalf("doctor: %q", out)
	}
	cliFails(t, cfg, refused, "doctor")
	cliFails(t, cfg, "converted by a newer version", "run", "backup")
	cliFails(t, cfg, "converted by a newer version", "automations", "delete", "backup")
	cliFails(t, cfg, "converted by a newer version", "automations", "trust", "backup", "--yes")
	must(t, refusing.Process.Signal(syscall.SIGTERM))
	if err := <-done; err != nil {
		t.Fatalf("the refusing daemon didn't stop when asked: %v", err)
	}
	now := files()
	for path := range now {
		if now[path] != was[path] {
			t.Errorf("%s changed:\n%s\nwas\n%s", path, now[path], was[path])
		}
	}
	for path := range was {
		if _, ok := now[path]; !ok {
			t.Errorf("%s is gone", path)
		}
	}
}
