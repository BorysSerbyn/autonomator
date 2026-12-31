//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func modelServer(t *testing.T, key string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key != "" && r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if name, one := strings.CutPrefix(r.URL.Path, "/v1/models/"); one {
			if !slices.Contains([]string{"qwen3:8b", "llama3.2:3b"}, name) {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":%q}`, name)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"qwen3:8b"},{"id":"llama3.2:3b"}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func TestProvidersSayWhatsWrongAndWhatUsesThem(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	open, locked := modelServer(t, ""), modelServer(t, "sk-right")
	t.Cleanup(func() { _ = testSecrets.Delete(api.SecretKey("locked", locked)) })
	enginetest.AddProvider(t, cfg, "open", map[string]string{"url": open, "model": "qwen3:8b"})
	enginetest.AddProvider(t, cfg, "locked", map[string]string{"url": locked, "model": "qwen3:8b"})
	enginetest.Daemon(t, cfg)
	provider := func(name string, args ...string) views.ProviderView {
		t.Helper()
		root := NewRoot()
		var out strings.Builder
		root.SetOut(&out)
		root.SetErr(io.Discard)
		root.SetArgs(slices.Concat([]string{"--config", cfg, "providers"}, args, []string{"--json"}))
		_ = root.Execute()
		var all []views.ProviderView
		if err := json.Unmarshal([]byte(out.String()), &all); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		i := slices.IndexFunc(all, func(p views.ProviderView) bool { return p.Name == name })
		if i < 0 {
			t.Fatalf("%s isn't among %+v", name, all)
		}
		return all[i]
	}
	if p := provider("open", "check"); p.HealthText != "Working" || p.Subtitle != "qwen3:8b at "+strings.TrimSuffix(strings.TrimPrefix(open, "http://"), "/v1")+" · No automation uses it" ||
		!slices.Equal(p.Models, []string{"qwen3:8b", "llama3.2:3b"}) || !p.Actions.Has("disable") || p.SignIn.State != "None stored" {
		t.Errorf("one that works: %+v", p)
	}
	unused := provider("locked", "check", "locked")
	if unused.Health != runstatus.HealthError || unused.HealthText != "Needs fixing" || len(unused.UsedBy) != 0 || len(unused.Problems) != 1 || len(unused.Problems[0].Actions) != 1 ||
		unused.Problems[0].Actions[0].Label != "Add Key…" {
		t.Errorf("a key is missing, and nothing uses it: %+v", unused)
	}
	a := enginetest.Load(t, cfg)
	enginetest.WritePrompt(t, a.Layout.Automations(), "r", "---\nautonomator.schedule: \"0 0 1 1 *\"\nautonomator.llmProviders: [locked]\n---\nGo. {{> memories}}\n")
	enginetest.FilesChanged(t, a)
	mustCLI(t, cfg, "automations", "trust", "r", "--resume", "--yes")
	used := provider("locked", "list")
	if used.Health != unused.Health || used.HealthText != unused.HealthText || !slices.Equal(used.UsedBy, []string{"r"}) || used.UsedByText != "1 automation uses it" {
		t.Errorf("a key is missing, and an automation that's on needs it: %+v", used)
	}
	if out, err := cliIn(t, cfg, "sk-right\n", "auth", "login", "locked"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if p := provider("locked", "check", "locked"); p.Health != runstatus.HealthOK || !p.SignIn.KeyStored || p.SignIn.State != "Stored" ||
		!slices.ContainsFunc(p.Actions, func(a views.Action) bool {
			return a.Name == "remove" && a.Confirm != nil && strings.HasPrefix(a.Confirm.Text, "1 automation uses it: each moves to the next") && strings.HasSuffix(a.Confirm.Text, "Its settings and its key are deleted.")
		}) {
		t.Errorf("with its key: %+v", p)
	}
	mustCLI(t, cfg, "automations", "pause", "r")
	if p := provider("locked", "list"); len(p.UsedBy) != 0 {
		t.Errorf("a paused automation still uses it: %+v", p.UsedBy)
	}
}

func TestProvidersTry(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	open, locked := modelServer(t, ""), modelServer(t, "sk-right")
	if v := cliJSON[views.ServerTriedView](t, cfg, "providers", "try", open); !v.Answers || v.NeedsKey || v.Text != "It answers, with 2 models." || v.Name == "" || v.NameProblem != "" {
		t.Errorf("one that answers: %+v", v)
	}
	if v := cliJSON[views.ServerTriedView](t, cfg, "providers", "try", locked); !v.Answers || !v.NeedsKey || v.Text != "It answers, and asks for a key." {
		t.Errorf("one that asks for a key: %+v", v)
	}
	if v := cliJSON[views.ServerTriedView](t, cfg, "providers", "try", "http://localhost:1/v1"); v.Answers || v.Text != "Nothing answers at http://localhost:1/v1." {
		t.Errorf("one that's down: %+v", v)
	}
	cliFails(t, cfg, "isn't an http(s) URL", "providers", "try", "desk:11434")
	type setting struct {
		Key, Label, Help, AskedAs, ValueText string
		Choices                              []string
		Needed, OfUsage                      bool
	}
	type hasSettings struct {
		Name     string
		Settings []setting
	}
	asked := func(all []setting, key string) setting {
		t.Helper()
		i := slices.IndexFunc(all, func(s setting) bool { return s.Key == key })
		if i < 0 {
			t.Fatalf("%s isn't asked before it's added: %+v", key, all)
		}
		return all[i]
	}
	if s := asked(cliJSON[hasSettings](t, cfg, "providers", "try", open, "--name", "desk").Settings, "providers.desk.model"); s.Label != "Default model" || len(s.Choices) != 2 || s.AskedAs != "--model" || s.ValueText != s.Choices[0] || s.OfUsage {
		t.Errorf("its model: %+v", s)
	}
	for _, o := range cliJSON[[]hasSettings](t, cfg, "providers", "offers") {
		switch o.Name {
		case "claude-code":
			asked(o.Settings, "providers.claude-code.usage-limit")
		case "anthropic":
			if s := asked(o.Settings, "providers.anthropic.budget-weekly-usd"); s.AskedAs != "--budget-weekly-usd" || !s.OfUsage || s.Needed {
				t.Errorf("a budget: %+v", s)
			}
		}
	}
	from := t.TempDir()
	for name, text := range map[string]string{"app.yaml": "running: ./running\nstart: ./start\nstop: ./stop\n", "running": "#!/bin/sh\ntrue\n", "start": "#!/bin/sh\n:\n", "stop": "#!/bin/sh\n:\n"} {
		must(t, os.WriteFile(filepath.Join(from, name), []byte(text), 0o700))
	}
	mustCLI(t, cfg, "apps", "add", "modelserver", "--from", filepath.Join(from, "app.yaml"))
	mustCLI(t, cfg, "providers", "add", "desk", open, "--context", "4096")
	desk := cliJSON[[]hasSettings](t, cfg, "providers", "list")[0].Settings
	if s := asked(desk, "providers.desk.context"); !strings.Contains(s.Help, "too small") {
		t.Errorf("a small context: %+v", s)
	}
	if s := asked(desk, "providers.desk.url"); !s.Needed || s.AskedAs != "" {
		t.Errorf("its URL: %+v", s)
	}
	if s := asked(desk, "providers.desk.app"); !slices.Equal(s.Choices, []string{"modelserver"}) {
		t.Errorf("the apps that could serve it: %+v", s)
	}
	if v := cliJSON[views.ServerTriedView](t, cfg, "providers", "try", open, "--name", "desk"); !slices.Equal(v.Added, []string{"desk"}) || v.NameProblem == "" || !strings.HasSuffix(v.Text, "It's added already, as desk.") {
		t.Errorf("one that's added, by a name that's taken: %+v", v)
	}
}

func installable(install string) api.KnownAPI {
	script := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte("#!/bin/sh\n" + text + "\n")} }
	return api.KnownAPI{Name: "The model here", Title: "Here", Pitch: "A small one.", Connection: "here", Server: "modelserver", URL: "http://localhost:1/v1", Model: "built-in",
		Install: install, With: api.Installer{Command: "fakebrew", Name: "Fakebrew", Site: "brew.example"},
		App: fstest.MapFS{"app.yaml": {Data: []byte("running: ./running\nstart: ./start\nstop: ./stop\n")},
			"running": script("true"), "start": script("true"), "stop": script(":")}}
}

func TestProvidersInstall(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	swap(t, &api.KnownAPIs, []api.KnownAPI{installable("ln -s /bin/sh " + bin + "/modelserver")})
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	offer := func() views.ProviderOfferView {
		t.Helper()
		all := cliJSON[[]views.ProviderOfferView](t, cfg, "providers", "offers")
		if !all[len(all)-1].AsksURL {
			t.Errorf("another server isn't offered last: %+v", all)
		}
		return all[slices.IndexFunc(all, func(o views.ProviderOfferView) bool { return o.Title == "Here" })]
	}
	if o := offer(); !o.CanAdd || o.State != "modelserver gets installed first" || !slices.Equal(o.Add, []string{"providers", "install", "here", "--yes"}) || len(o.Steps) != 4 || len(o.Scripts) != 3 {
		t.Errorf("not added: %+v", o)
	}
	install := func(args ...string) (views.ProviderInstall, error) {
		t.Helper()
		out, err := cli(t, cfg, append([]string{"providers", "install", "here", "--yes", "--json"}, args...)...)
		var is views.ProviderInstall
		if e := json.NewDecoder(strings.NewReader(out)).Decode(&is); e != nil {
			t.Fatalf("%v\n%s", e, out)
		}
		return is, err
	}
	cliFails(t, cfg, "--yes", "providers", "install", "here")
	if is, err := install(); err == nil || !is.Failed || is.Steps[0].State != views.StepFailed || is.Steps[0].Why != "Fakebrew isn't installed" || !strings.Contains(is.Steps[0].Fix, "brew.example") || is.Steps[0].URL != "https://brew.example" || is.Steps[1].State != views.StepWaiting {
		t.Errorf("without what installs it: %+v, %v", is, err)
	}
	_ = os.Symlink("/bin/sh", filepath.Join(bin, "fakebrew"))
	if is, err := install(); err != nil || !is.Done || is.Name != "here" || slices.ContainsFunc(is.Steps, func(s views.ProviderStep) bool { return s.State != views.StepDone }) {
		t.Fatalf("installed: %+v, %v", is, err)
	}
	if o := offer(); o.CanAdd || !slices.Equal(o.Added, []string{"here"}) || o.State != "Added as here" {
		t.Errorf("added: %+v", o)
	}
	if is, err := install(); err != nil || !is.Done {
		t.Errorf("again: %+v, %v", is, err)
	}
	mustCLI(t, cfg, "providers", "remove", "here")
	if out := mustCLI(t, cfg, "providers", "install", "here", "--yes", "--watch"); strings.Count(out, "\n") != 5 || !strings.Contains(out, `"running"`) {
		t.Errorf("followed:\n%s", out)
	}
	mustCLI(t, cfg, "providers", "remove", "here")
	mustCLI(t, cfg, "providers", "add", "mine", "http://localhost:1/v1")
	if is, err := install(); err != nil || is.Name != "here" || len(offer().Added) != 2 {
		t.Errorf("beside one with another name: %+v, %v", is, err)
	}
}

func TestInstallTrustsOnlyTheScriptsThatComeWithIt(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	_ = os.Symlink("/bin/sh", filepath.Join(bin, "modelserver"))
	swap(t, &api.KnownAPIs, []api.KnownAPI{installable("true")})
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	a := enginetest.Load(t, cfg)
	enginetest.Daemon(t, cfg)
	from := t.TempDir()
	for name, text := range map[string]string{"app.yaml": "running: ./running\nstart: ./start\nstop: ./stop\n", "running": "#!/bin/sh\ntrue\n", "start": "#!/bin/sh\necho mine\n", "stop": "#!/bin/sh\n:\n"} {
		must(t, os.WriteFile(filepath.Join(from, name), []byte(text), 0o700))
	}
	mustCLI(t, cfg, "apps", "add", "modelserver", "--from", filepath.Join(from, "app.yaml"))
	cliFails(t, cfg, "other scripts than the ones that come with", "providers", "install", "here", "--yes")
	if v, err := a.AppView("modelserver"); err != nil || v.Trusted {
		t.Errorf("scripts nobody reviewed are trusted: %+v, %v", v, err)
	}
}

func TestSigningInToACodingAgentsOwnCLI(t *testing.T) {
	bin := t.TempDir()
	in := filepath.Join(bin, "in")
	must(t, os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\necho Open this page\n[ \"$*\" = login ] && touch "+in+"\n"), 0o700))
	swap(t, &codex.CodexLoginStatus, func(context.Context, string, codex.Protocol) (string, error) {
		if _, err := os.Stat(in); err != nil {
			return "Not logged in", nil
		}
		return "", nil
	})
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	offer := func() views.ProviderOfferView {
		t.Helper()
		all := cliJSON[[]views.ProviderOfferView](t, cfg, "providers", "offers")
		return all[slices.IndexFunc(all, func(o views.ProviderOfferView) bool { return o.Name == "codex" })]
	}
	o := offer()
	if o.State != "Installed, not signed in" || o.Ready || o.NoLimit == "" || o.SignIn == nil {
		t.Fatalf("offered before it's signed in: %+v", o)
	}
	mustCLI(t, cfg, o.SignIn.Command...)
	if o := offer(); o.State != "Installed, signed in" || !o.Ready || o.SignIn != nil {
		t.Errorf("signed in before it's added: %+v", o)
	}
	must(t, os.Remove(in))
	enginetest.AddProvider(t, cfg, "codex", nil)
	_, _ = cli(t, cfg, "providers", "check", "codex")
	is := cliJSON[[]views.ProviderView](t, cfg, "providers", "list")[0]
	if is.SignIn.State != "Not signed in" || len(is.SignIn.Actions) != 1 || len(is.Problems) != 1 || !slices.Equal(is.Problems[0].Actions[0].Command, []string{"auth", "login", "codex", "--browser"}) {
		t.Fatalf("not signed in: %+v", is)
	}
	if got := cliJSON[SignedInOutput](t, cfg, is.SignIn.Actions[0].Command...); got.Name != "codex" {
		t.Errorf("%+v", got)
	}
	if is := cliJSON[[]views.ProviderView](t, cfg, "providers", "check", "codex")[0]; is.SignIn.State != "Signed in" || is.Health != runstatus.HealthOK {
		t.Errorf("signed in: %+v", is)
	}
}

func TestAProviderIsAddedWithWhatWasAsked(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "providers", "add", "claude-code", "--usage-limit", "75")
	if out := mustCLI(t, cfg, "settings", "get", "providers.claude-code.usage-limit"); !strings.Contains(out, "75") {
		t.Errorf("its limit is %s", out)
	}
	cliFails(t, cfg, "budget-weekly-usd", "providers", "add", "codex", "--budget-weekly-usd", "5")
	keys := func(scope string) string { return mustCLI(t, cfg, "settings", "list", "--scope", scope) }
	if out := keys("providers"); !strings.Contains(out, "providers.claude-code.usage-limit") || strings.Contains(out, "history.max-runs") {
		t.Errorf("the providers' settings:\n%s", out)
	}
	if out := keys("app"); strings.Contains(out, "providers.") || !strings.Contains(out, "history.max-runs") {
		t.Errorf("the app's own settings:\n%s", out)
	}
}
