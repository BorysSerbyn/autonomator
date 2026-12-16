package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func rowsCalled(rows []views.DependencyRow, called string) []views.DependencyRow {
	var out []views.DependencyRow
	for _, r := range rows {
		if r.Called == called {
			out = append(out, r)
		}
	}
	return out
}

func cliJSON[T any](t *testing.T, cfg string, args ...string) T {
	t.Helper()
	root := NewRoot(nil)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"--config", cfg}, append(args, "--json")...))
	if err := root.Execute(); err != nil {
		t.Fatalf("%v\n%s%s", err, out.String(), errOut.String())
	}
	var v T
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return v
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func ok[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		must(t, err)
		return v
	}
}

func swap[T any](t *testing.T, p *T, v T) {
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func cliFails(t *testing.T, cfg, want string, args ...string) {
	t.Helper()
	out, err := cli(t, cfg, args...)
	if err == nil || !strings.Contains(out+err.Error(), want) {
		t.Errorf("%v: want it refused with %q, got %v\n%s", args, want, err, out)
	}
}

func cliSays(t *testing.T, cfg, want string, args ...string) {
	t.Helper()
	if out, err := cli(t, cfg, args...); err != nil || !strings.Contains(out, want) {
		t.Errorf("%v: want %q, got %v\n%s", args, want, err, out)
	}
}

func mustCLI(t *testing.T, cfg string, args ...string) string {
	t.Helper()
	out, err := cli(t, cfg, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func cli(t *testing.T, cfg string, args ...string) (string, error) {
	t.Helper()
	return cliIn(t, cfg, "", args...)
}

func cliIn(t *testing.T, cfg, in string, args ...string) (string, error) {
	t.Helper()
	root := NewRoot(nil)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(in))
	root.SetArgs(append([]string{"--config", cfg}, args...))
	err := root.Execute()
	return out.String(), err
}

func signInServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp"
}

func TestPluginsAddRemove(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	remote := signInServer(t)
	for want, args := range map[string][]string{
		"nothing added":                 {"gone", "--url", "http://127.0.0.1:1/mcp"},
		"secret reference":              {"acme", "--url", remote, "--auth", "headers"},
		"can't name a plugin":           {"a/b", "--command", "x"},
		`unknown permission "keyboard"`: {"keys", "--command", "/bin/true", "--permission", "keyboard"},
	} {
		cliFails(t, cfg, want, append([]string{"plugins", "add"}, args...)...)
	}
	_ = os.WriteFile(cfg, []byte("# keep me\nsettings:\n  llm.backend: claude-code\n"), 0o600)
	keys := []string{"shared-token", "one-key", "two-key"}
	t.Cleanup(func() {
		for _, k := range keys {
			_ = testSecrets.Delete(k)
		}
	})
	for _, n := range []string{"one", "two"} {
		out, err := cli(t, cfg, "plugins", "add", n, "--url", remote, "--auth", "headers", "--header", "Authorization=Bearer {shared-token}", "--header", "X-Own={"+n+"-key}")
		if err != nil || !strings.Contains(out, "auth login "+n) {
			t.Fatalf("add: %s %v", out, err)
		}
	}
	if b, _ := os.ReadFile(cfg); !strings.Contains(string(b), "# keep me") || !strings.Contains(string(b), "{shared-token}") {
		t.Fatalf("config not edited in place:\n%s", b)
	}
	for _, k := range keys {
		_ = testSecrets.Set(k, "v")
	}
	mustCLI(t, cfg, "plugins", "remove", "one")
	for k, kept := range map[string]bool{"shared-token": true, "one-key": false, "two-key": true} {
		if _, err := testSecrets.Get(k); (err == nil) != kept {
			t.Errorf("%s kept %v, want %v", k, err == nil, kept)
		}
	}
}

func withNotesServer(t *testing.T, cfg string) {
	t.Helper()
	b, _ := os.ReadFile(cfg)
	if strings.Contains(string(b), "mcpServers:") {
		t.Fatal("the config already declares servers")
	}
	_ = os.MkdirAll(filepath.Dir(cfg), 0o700)
	must(t, os.WriteFile(cfg, append(b, "\nmcpServers:\n  notes:\n    command: /nonexistent/notes-server\n"...), 0o600))
}

func TestRoutineCreateAndDelete(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	withNotesServer(t, cfg)
	src := "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.servers: [notes]\nautonomator.schedule: \"0 9 * * *\"\n---\nhi {{> memories}}\n"
	var wg sync.WaitGroup
	wins := make(chan bool, 8)
	for range 8 {
		wg.Go(func() {
			_, err := cli(t, cfg, "routines", "create", "dup", "--source", src)
			wins <- err == nil
		})
	}
	wg.Wait()
	close(wins)
	n := 0
	for w := range wins {
		if w {
			n++
		}
	}
	if out, _ := cli(t, cfg, "settings", "get", "routines.dup.enabled"); n != 1 || !strings.Contains(out, "false") {
		t.Fatalf("%d creates succeeded; enabled: %s", n, out)
	}
	mustCLI(t, cfg, "routines", "delete", "dup")
	if b, _ := os.ReadFile(cfg); strings.Contains(string(b), "routines.dup.") {
		t.Fatalf("settings left behind:\n%s", b)
	}
}

func TestPluginAccounts(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	remote := signInServer(t)
	mustCLI(t, cfg, "plugins", "add", "acme", "--url", remote, "--auth", "headers", "--header", "Authorization=Bearer {acme-key}")
	cliSays(t, cfg, "auth login acme-two", "plugins", "add", "acme-two", "--account-of", "acme")
	for _, args := range [][]string{{"acme-three", "--account-of", "acme-two"}, {"acme-two", "--command", "x"}, {"acme-four", "--account-of", "acme", "--url", remote}} {
		cliFails(t, cfg, "", append([]string{"plugins", "add"}, args...)...)
	}
	if rows := cliJSON[[]views.PluginView](t, cfg, "plugins", "list"); len(rows) < 2 || !strings.Contains(rows[0].AccountOf+rows[1].AccountOf, "acme") {
		t.Fatalf("plugins list: %+v", rows)
	}
	if out, _ := cli(t, cfg, "auth", "status"); !strings.Contains(out, "(an account of acme)") {
		t.Fatalf("auth status:\n%s", out)
	}
	cliFails(t, cfg, "acme-two", "plugins", "remove", "acme")
	cliSays(t, cfg, "an account of acme", "plugins", "remove", "acme-two")
}

func TestABrokenSettingIsAWarningInTextOutput(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	must(t, os.WriteFile(cfg, []byte("settings:\n  llm.backend: claude-code\n  routines.r.timeout: soon\n"), 0o600))
	enginetest.Daemon(t, cfg)
	cliSays(t, cfg, "warning: r: ", "routines", "list")
	if out, _ := cli(t, cfg, "routines", "list", "--json"); strings.Contains(out, "warning:") {
		t.Fatalf("a warning in JSON output:\n%s", out)
	}
}
