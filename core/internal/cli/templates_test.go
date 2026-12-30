//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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
	return "---\nautonomator.llmProviders: [claude-code]\nautonomator.version: \"" + version + "\"\nautonomator.changes: Now " + version + "\n" +
		"autonomator.outcome: {done: Posted., nothingToDo: []}\nautonomator.schedule: \"0 8 * * 1-5\"\n" +
		"autonomator.parameters:\n  - {name: channel, type: string}\n  - {name: lookback, type: duration, default: 72h}\n---\n" + body + " {{channel}}.\n"
}

func TestTemplatesInstall(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	dir := useTemplates(t, nil)
	enginetest.Daemon(t, cfg)
	cliFails(t, cfg, "no templates", "templates", "install", "personal/digest")
	putTemplates(t, dir, map[string]string{
		"personal/digest.prompt": digest("1.0", "Post"),
		"personal/sweep.prompt":  "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.backends: [claude-code]\n---\nSweep.\n",
	})
	installed := filepath.Join(filepath.Dir(cfg), "automations", "prompts", "digest.prompt")
	cliFails(t, cfg, "channel", "templates", "install", "personal/digest")
	cliFails(t, cfg, " params.lookback: want", "templates", "install", "personal/digest", "--set", "channel=C1", "--set", "lookback=soon")
	if _, err := os.Stat(installed); !os.IsNotExist(err) {
		t.Fatal("a failed install left a routine behind")
	}
	mustCLI(t, cfg, "templates", "install", "personal/digest", "--set", "channel=C1")
	mustCLI(t, cfg, "templates", "install", "personal/digest", "--as", "digest-team", "--set", "channel=C2")
	for name, channel := range map[string]string{"digest": "C1", "digest-team": "C2"} {
		got := map[string]string{}
		for _, s := range cliJSON[[]settings.State](t, cfg, "settings", "list", "--routine", name) {
			got[s.Key] = s.ValueText
		}
		if prefix := "automations." + name + ".params."; got[prefix+"channel"] != channel || got[prefix+"lookback"] != "72h" {
			t.Fatalf("%s: %+v", name, got)
		}
	}
	mustCLI(t, cfg, "templates", "install", "personal/sweep")
	if l := cliJSON[views.HookView](t, cfg, "automations", "show", "sweep").LLMProviders; len(l.List) != 1 || l.List[0].Name != "claude-code" {
		t.Fatalf("written before llmProviders, it runs on %+v", l)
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
		"personal/cleaner/routine.yaml":            "executable: ./clean\nwrites: true\n",
		"personal/cleaner/clean":                   "#!/bin/sh\ntrue\n",
	})
	stop := enginetest.Daemon(t, cfg)
	rows := map[string]views.TemplateInfo{}
	for _, r := range cliJSON[[]views.TemplateInfo](t, cfg, "templates", "list") {
		rows[r.ID] = r
	}
	if h := rows["github/pr-review-requested"]; len(rows) != 2 || len(h.With) != 1 || h.With[0].ID != "github/gh-reviews" || h.Params[0].Name != "login" {
		t.Fatalf("listed %+v", rows)
	}
	cliFails(t, cfg, "login", "templates", "install", "github/pr-review-requested")
	got := cliJSON[InstallOutput](t, cfg, "templates", "install", "github/pr-review-requested", "--set", "login=rick")
	if got.Kind != "hook" || len(got.Also) != 1 || got.Also[0].Name != "gh-reviews" {
		t.Fatalf("%+v", got)
	}
	if h := cliJSON[views.HookView](t, cfg, "hooks", "show", "pr-review-requested"); h.Enabled || h.Trusted {
		t.Fatalf("hook on or trusted: %+v", h)
	}
	stop()
	putTemplates(t, dir, map[string]string{"github/src/gh.sh": "#!/bin/sh\necho v2\n"})
	enginetest.Daemon(t, cfg)
	if ups := outdated(t, cfg); len(ups["pr-review-requested"].With) != 1 || ups["gh-reviews"].Kind != "stream" {
		t.Fatalf("offered: %+v", ups)
	}
	if out := cliJSON[OverrideOutput](t, cfg, "templates", "override", "pr-review-requested", "--skip-rest"); len(out.Skipped) != 0 {
		t.Fatalf("skipped the stream overridden with it: %+v", out)
	}
	for _, exe := range []string{"automations/programs/pr-review-requested/gh", "streams/gh-reviews/gh"} {
		if b, _ := os.ReadFile(filepath.Join(data, exe)); !strings.Contains(string(b), "v2") {
			t.Fatalf("%s not rebuilt: %s", exe, b)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(data, "streams/gh-reviews/stream.yaml")); !strings.Contains(string(b), `[author, "rick"]`) {
		t.Fatalf("the stream's value is lost:\n%s", b)
	}
	if s := cliJSON[views.StreamView](t, cfg, "streams", "show", "gh-reviews"); s.Trusted {
		t.Fatal("an untrusted stream became trusted")
	}
}

func TestATemplateIsToldByTheParametersItsRoutineDeclaresNow(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	one := strings.Replace(digest("1.0", "Post"), "  - {name: lookback, type: duration, default: 72h}\n", "", 1)
	useTemplates(t, map[string]string{"personal/digest.prompt": one, "github/digest.prompt": digest("1.0", "Tell")})
	mine := filepath.Join(filepath.Dir(cfg), "automations", "prompts", "digest.prompt")
	must(t, os.MkdirAll(filepath.Dir(mine), 0o700))
	must(t, os.WriteFile(mine, []byte(digest("1.0", "My own")), 0o600))
	stop := enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "settings", "set", "automations.digest.params.channel", "C1")
	mustCLI(t, cfg, "settings", "set", "automations.digest.params.lookback", "24h")
	stop()
	must(t, os.WriteFile(mine, []byte(strings.Replace(one, "Post", "My own", 1)), 0o600))
	enginetest.Daemon(t, cfg)
	if u := outdated(t, cfg, "--all")["digest"]; u.Template != "personal/digest" {
		t.Fatalf("%+v", u)
	}
	mustCLI(t, cfg, "settings", "reset", "automations.digest.params.lookback")
}

func TestTemplateUpdates(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	plain := "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: Posted., nothingToDo: []}\n---\nStand.\n"
	dir := useTemplates(t, map[string]string{"personal/digest.prompt": digest("1.0", "Post"),
		"projects/acme/standup.prompt": "---\nautonomator.version: \"1.0\"\n" + plain[4:]})
	routine := filepath.Join(filepath.Dir(cfg), "automations", "prompts", "digest.prompt")
	enginetest.WritePrompt(t, filepath.Join(filepath.Dir(cfg), "automations"), "standup", plain)
	stop := enginetest.Daemon(t, cfg)
	updated := func(files map[string]string) {
		stop()
		putTemplates(t, dir, files)
		stop = enginetest.Daemon(t, cfg)
	}
	cliJSON[InstallOutput](t, cfg, "templates", "install", "personal/digest", "--set", "channel=C1")
	if ups := outdated(t, cfg, "--all"); len(ups) != 0 {
		t.Fatalf("just installed, or the template's content but its version line, offered: %+v", ups)
	}
	mustCLI(t, cfg, "automations", "trust", "digest", "--yes")
	updated(map[string]string{"personal/digest.prompt": digest("2.0", "Post now"), "projects/acme/standup.prompt": "---\nautonomator.version: \"1.0\"\n" + strings.Replace(plain[4:], "Stand.", "Stand up.", 1)})
	ups := outdated(t, cfg)
	if u := ups["digest"]; u.Edited != engine.EditedNo || u.InstalledVersion != "1.0" || u.Version != "2.0" || u.Changes != "Now 2.0" {
		t.Fatalf("offered: %+v", u)
	}
	if u := ups["standup"]; u.Template != "projects/acme/standup" || u.Edited != engine.EditedNo {
		t.Fatalf("matched: %+v", u)
	}
	if out := ok(cli(t, cfg, "templates", "override", "digest", "--skip-rest"))(t); !strings.Contains(out, "still trusted") || !strings.Contains(out, "Left as they are: the automation standup.") {
		t.Fatalf("override --skip-rest: %s", out)
	}
	if ups := outdated(t, cfg, "--all"); !ups["standup"].Skipped {
		t.Fatalf("the rest wasn't left as it is: %+v", ups)
	}
	if b, _ := os.ReadFile(routine); string(b) != digest("2.0", "Post now") {
		t.Fatalf("routine is now:\n%s", b)
	}
	must(t, os.WriteFile(routine, []byte(digest("2.0", "My own")), 0o600))
	updated(map[string]string{"personal/digest.prompt": digest("3.0", "Post later")})
	cliSays(t, cfg, "digest", "templates", "list")
	if u := outdated(t, cfg)["digest"]; u.Edited != engine.EditedYes {
		t.Fatalf("edit not seen: %+v", u)
	}
	cliJSON[SkipOutput](t, cfg, "templates", "skip", "digest")
	updated(map[string]string{"personal/digest.prompt": strings.Replace(digest("4.0", "Post {{team}}"), "  - {name: channel, type: string}\n",
		"  - {name: channel, type: string}\n  - {name: team, type: string}\n", 1)})
	if u := outdated(t, cfg)["digest"]; !strings.Contains(u.Blocked, "team") {
		t.Fatalf("blocked: %+v", u)
	}
	cliFails(t, cfg, "", "templates", "override", "digest")
}

func TestAMachineSetToNeedNoProviderTakesNoPromptUntilItHasOne(t *testing.T) {
	useTemplates(t, map[string]string{
		"personal/digest.prompt":         "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nDigest.\n",
		"personal/cleaner/template.yaml": "description: Cleans up\n",
		"personal/cleaner/routine.yaml":  "executable: ./clean\nwrites: true\n",
		"personal/cleaner/clean":         "#!/bin/sh\ntrue\n",
	})
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	source := "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo. {{> memories}}\n"
	refuses := func(fix string) {
		t.Helper()
		for _, args := range [][]string{{"automations", "create", "brief", "--source", source}, {"templates", "install", "personal/digest"}} {
			if out, err := cli(t, cfg, args...); err == nil || !strings.Contains(err.Error()+out, "no provider is enabled") || !strings.Contains(err.Error()+out, fix) {
				t.Errorf("%v: %v %s", args, err, out)
			}
		}
		if rows := cliJSON[[]views.TemplateInfo](t, cfg, "templates", "list"); len(rows) != 1 || rows[0].ID != "personal/cleaner" {
			t.Errorf("it offers %+v", rows)
		}
	}
	takes := func(name string) {
		t.Helper()
		mustCLI(t, cfg, "automations", "create", name, "--source", source)
		mustCLI(t, cfg, "templates", "install", "personal/digest", "--as", name+"-digest")
		if rows := cliJSON[[]views.TemplateInfo](t, cfg, "templates", "list"); len(rows) != 2 {
			t.Errorf("it offers %+v", rows)
		}
	}
	mustCLI(t, cfg, "providers", "disable", "claude-code")
	takes("while-disabled")
	mustCLI(t, cfg, "settings", "set", "llm.needs-provider", "false")
	refuses("providers enable claude-code")
	mustCLI(t, cfg, "automations", "update", "standup", "--source", source)
	mustCLI(t, cfg, "providers", "enable", "claude-code")
	takes("with-one")
	mustCLI(t, cfg, "providers", "remove", "claude-code")
	refuses("providers add claude-code")
	mustCLI(t, cfg, "templates", "install", "personal/cleaner")
	enginetest.WritePrompt(t, a.Layout.Automations(), "dropped", source)
	enginetest.FilesChanged(t, a)
	for _, args := range [][]string{{"run", "standup", "--dry-run"}, {"start", "standup"}, {"automations", "check", "dropped"}} {
		if out, err := cli(t, cfg, args...); err == nil || !strings.Contains(err.Error()+out, "none of its providers is set up and enabled") {
			t.Errorf("%v: %v %s", args, err, out)
		}
	}
	if out, _ := cli(t, cfg, "doctor"); strings.Contains(out, "sign in") || strings.Contains(out, "API key") {
		t.Errorf("doctor asks for a provider: %s", out)
	}
	if p := setupAbout(t, cfg, "No provider is set up"); p != nil {
		t.Errorf("setup asks for a provider: %+v", p)
	}
	mustCLI(t, cfg, "settings", "reset", "llm.needs-provider")
	takes("before-the-first")
}
