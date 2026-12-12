//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

func useTemplates(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	putTemplates(t, dir, files)
	swap(t, &product.TemplatesDir, dir)
	return dir
}

func putTemplates(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for path, body := range files {
		mode := os.FileMode(0o600)
		if strings.HasPrefix(body, "#!") {
			mode = 0o755
		}
		p := filepath.Join(dir, path)
		must(t, os.MkdirAll(filepath.Dir(p), 0o700))
		must(t, os.WriteFile(p, []byte(body), mode))
	}
}

func outdated(t *testing.T, cfg string, args ...string) map[string]engine.TemplateUpdate {
	t.Helper()
	m := map[string]engine.TemplateUpdate{}
	for _, u := range cliJSON[[]engine.TemplateUpdate](t, cfg, append([]string{"templates", "outdated"}, args...)...) {
		m[u.Name] = u
	}
	return m
}

func digest(version, body string) string {
	return "---\nautonomator.version: \"" + version + "\"\nautonomator.changes: Now " + version + "\n" +
		"autonomator.outcome: {done: Posted., nothingToDo: []}\nautonomator.schedule: \"0 8 * * 1-5\"\n" +
		"autonomator.parameters:\n  - {name: channel, type: string}\n  - {name: lookback, type: duration, default: 72h}\n---\n" + body + " {{channel}}.\n"
}

func TestTemplatesInstall(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	dir := useTemplates(t, nil)
	cliFails(t, cfg, "no templates", "templates", "install", "personal/digest")
	putTemplates(t, dir, map[string]string{
		"personal/digest.prompt": digest("1.0", "Post"),
		"personal/sweep.prompt":  "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.backends: [claude-code]\n---\nSweep.\n",
	})
	installed := filepath.Join(filepath.Dir(cfg), "routines", "digest.prompt")
	cliFails(t, cfg, "channel", "templates", "install", "personal/digest")
	if _, err := os.Stat(installed); !os.IsNotExist(err) {
		t.Fatal("a failed install left a routine behind")
	}
	mustCLI(t, cfg, "templates", "install", "personal/digest", "--set", "channel=C1")
	mustCLI(t, cfg, "templates", "install", "personal/digest", "--as", "digest-team", "--set", "channel=C2")
	a := ok(loadTest(cfg, nil))(t)
	set, _ := routines.Load(a.Layout.Routines())
	for name, channel := range map[string]string{"digest": "C1", "digest-team": "C2"} {
		r, _ := set.Find(name)
		if c, err := a.LLMConfig(r); err != nil || c.Params["channel"] != channel || c.Params["lookback"] != "72h" {
			t.Fatalf("%s: %+v %v", name, c, err)
		}
	}
	mustCLI(t, cfg, "settings", "set", "llm.backend", "claude-api")
	if _, err := cli(t, cfg, "templates", "install", "personal/sweep"); err == nil ||
		!strings.Contains(err.Error(), "works only with the claude-code backend, and llm.backend is api") {
		t.Fatalf("install on api: %v", err)
	}
}

func TestTemplatesInstallFolders(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	data := filepath.Dir(cfg)
	dir := useTemplates(t, map[string]string{
		"github/src/gh.sh":                         "#!/bin/sh\necho v1\n",
		"github/gh-reviews/template.yaml":          "version: \"1.0\"\nparams: [{name: login, type: string}]\nbuild: {command: [cp, gh.sh, \"{{output}}\"], dir: ../src}\n",
		"github/gh-reviews/stream.yaml":            "description: PRs\nexecutable: ./gh\nmode: poll\ninterval: 5m\nargs: [author, \"{{login}}\"]\nevents: {review.requested: A review is requested}\n",
		"github/pr-review-requested/template.yaml": "version: \"1.0\"\nbuild: {command: [cp, gh.sh, \"{{output}}\"], dir: ../src}\n",
		"github/pr-review-requested/hook.yaml":     "description: Review requests\nexecutable: ./gh\nwrites: false\nargs: [notify]\non: {stream: gh-reviews, type: review.requested}\n",
		"personal/cleaner/template.yaml":           "description: Cleans up\n",
		"personal/cleaner/program.yaml":            "executable: ./clean\nwrites: true\n",
		"personal/cleaner/clean":                   "#!/bin/sh\ntrue\n",
	})
	rows := map[string]engine.TemplateInfo{}
	for _, r := range cliJSON[[]engine.TemplateInfo](t, cfg, "templates", "list") {
		rows[r.ID] = r
	}
	if h := rows["github/pr-review-requested"]; len(rows) != 2 || h.WithStream == nil || h.WithStream.ID != "github/gh-reviews" || h.Params[0].Name != "login" {
		t.Fatalf("listed %+v", rows)
	}
	cliFails(t, cfg, "login", "templates", "install", "github/pr-review-requested")
	got := cliJSON[InstallOutput](t, cfg, "templates", "install", "github/pr-review-requested", "--set", "login=rick")
	if got.Kind != "hook" || len(got.Also) != 1 || got.Also[0].Name != "gh-reviews" {
		t.Fatalf("%+v", got)
	}
	if h := cliJSON[engine.HookView](t, cfg, "hooks", "show", "pr-review-requested"); h.Enabled || h.Trusted {
		t.Fatalf("hook on or trusted: %+v", h)
	}
	putTemplates(t, dir, map[string]string{"github/src/gh.sh": "#!/bin/sh\necho v2\n"})
	if ups := outdated(t, cfg); len(ups["pr-review-requested"].With) != 1 || ups["gh-reviews"].Kind != "stream" {
		t.Fatalf("offered: %+v", ups)
	}
	cliJSON[OverrideOutput](t, cfg, "templates", "override", "pr-review-requested")
	for _, exe := range []string{"hooks/pr-review-requested/gh", "streams/gh-reviews/gh"} {
		if b, _ := os.ReadFile(filepath.Join(data, exe)); !strings.Contains(string(b), "v2") {
			t.Fatalf("%s not rebuilt: %s", exe, b)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(data, "streams/gh-reviews/stream.yaml")); !strings.Contains(string(b), `[author, "rick"]`) {
		t.Fatalf("the stream's value is lost:\n%s", b)
	}
	if s := cliJSON[engine.StreamView](t, cfg, "streams", "show", "gh-reviews"); s.Trusted {
		t.Fatal("an untrusted stream became trusted")
	}
}

func TestTemplateUpdates(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	plain := "---\nautonomator.outcome: {done: Posted., nothingToDo: []}\n---\nStand.\n"
	dir := useTemplates(t, map[string]string{"personal/digest.prompt": digest("1.0", "Post"),
		"projects/acme/standup.prompt": "---\nautonomator.version: \"1.0\"\n" + plain[4:]})
	routine := filepath.Join(filepath.Dir(cfg), "routines", "digest.prompt")
	_ = os.MkdirAll(filepath.Dir(routine), 0o700)
	_ = os.WriteFile(filepath.Join(filepath.Dir(routine), "standup.prompt"), []byte(plain), 0o600)
	cliJSON[InstallOutput](t, cfg, "templates", "install", "personal/digest", "--set", "channel=C1")
	a, err := loadTest(cfg, nil)
	if err != nil || a.RecordMatchedInstalls() != nil {
		t.Fatal(err)
	}
	if ups := outdated(t, cfg, "--all"); len(ups) != 0 {
		t.Fatalf("just installed, or the template's content but its version line, offered: %+v", ups)
	}
	mustCLI(t, cfg, "routines", "trust", "digest", "--yes")
	putTemplates(t, dir, map[string]string{"personal/digest.prompt": digest("2.0", "Post now"), "projects/acme/standup.prompt": "---\nautonomator.version: \"1.0\"\n" + strings.Replace(plain[4:], "Stand.", "Stand up.", 1)})
	ups := outdated(t, cfg)
	if u := ups["digest"]; u.Edited != engine.EditedNo || u.InstalledVersion != "1.0" || u.Version != "2.0" || u.Changes != "Now 2.0" {
		t.Fatalf("offered: %+v", u)
	}
	if u := ups["standup"]; u.Template != "projects/acme/standup" || u.Edited != engine.EditedNo {
		t.Fatalf("matched: %+v", u)
	}
	cliSays(t, cfg, "still trusted", "templates", "override", "digest")
	if b, _ := os.ReadFile(routine); string(b) != digest("2.0", "Post now") {
		t.Fatalf("routine is now:\n%s", b)
	}
	must(t, os.WriteFile(routine, []byte(digest("2.0", "My own")), 0o600))
	putTemplates(t, dir, map[string]string{"personal/digest.prompt": digest("3.0", "Post later")})
	cliSays(t, cfg, "digest", "templates", "list")
	if u := outdated(t, cfg)["digest"]; u.Edited != engine.EditedYes {
		t.Fatalf("edit not seen: %+v", u)
	}
	cliJSON[SkipOutput](t, cfg, "templates", "skip", "digest")
	putTemplates(t, dir, map[string]string{"personal/digest.prompt": strings.Replace(digest("4.0", "Post {{team}}"), "  - {name: channel, type: string}\n",
		"  - {name: channel, type: string}\n  - {name: team, type: string}\n", 1)})
	if u := outdated(t, cfg)["digest"]; !strings.Contains(u.Blocked, "team") {
		t.Fatalf("blocked: %+v", u)
	}
	cliFails(t, cfg, "", "templates", "override", "digest")
}

func TestNoModelBackendCommands(t *testing.T) {
	useTemplates(t, map[string]string{
		"personal/digest.prompt":         "---\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nDigest.\n",
		"personal/cleaner/template.yaml": "description: Cleans up\n",
		"personal/cleaner/program.yaml":  "executable: ./clean\nwrites: true\n",
		"personal/cleaner/clean":         "#!/bin/sh\ntrue\n",
	})
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	mustCLI(t, cfg, "settings", "set", "llm.backend", "none")
	const why = "no model backend (llm.backend is none)"
	prompt := hookFiles(t, "brief.prompt", "---\nautonomator.on: {stream: cal, type: meeting.started}\nautonomator.outcome: {done: Briefed, nothingToDo: []}\n---\nBrief me.\n", "", "")
	for _, args := range [][]string{
		{"routines", "create", "digest", "--source", "---\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n"},
		{"hooks", "add", "brief", "--from", prompt},
		{"templates", "install", "personal/digest"},
		{"run", "standup", "--dry-run"},
		{"start", "standup"},
	} {
		if out, err := cli(t, cfg, args...); err == nil || !strings.Contains(err.Error()+out, why) {
			t.Errorf("%v: %v %s", args, err, out)
		}
	}
	if out, _ := cli(t, cfg, "doctor"); strings.Contains(out, "sign in") || strings.Contains(out, "API key") {
		t.Errorf("doctor asks for a backend: %s", out)
	}
	if st := setupStep(t, cfg, engine.StepBackend, ""); !st.Done {
		t.Errorf("setup asks for a backend: %+v", st)
	}
	if rows := cliJSON[[]engine.TemplateInfo](t, cfg, "templates", "list"); len(rows) != 1 || rows[0].ID != "personal/cleaner" {
		t.Fatalf("templates list: %+v", rows)
	}
	mustCLI(t, cfg, "templates", "install", "personal/cleaner")
	mustCLI(t, cfg, "settings", "set", "llm.backend", "claude-code")
	mustCLI(t, cfg, "run", "standup", "--dry-run")
}
