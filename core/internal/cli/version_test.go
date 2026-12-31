package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestVersionJSON(t *testing.T) {
	if v := cliJSON[map[string]string](t, filepath.Join(t.TempDir(), "config.yaml"), "version"); v["version"] != product.Version {
		t.Fatalf("%v, want %q", v, product.Version)
	}
}

func TestUpdateFallsBackToSource(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) }))
	defer releases.Close()
	privateReleases(t, releases.URL, "pt/none")
	t.Setenv("GH_TOKEN", "pt-token")

	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	origin, clone := t.TempDir(), filepath.Join(t.TempDir(), "clone")
	git(origin, "init", "-q")
	git(origin, "commit", "-q", "--allow-empty", "-m", "x")
	git(origin, "tag", "v99.0.0")
	git(origin, "clone", "-q", origin, clone)

	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "settings", "set", "update.source-dir", clone)
	out, err := cli(t, cfg, "update", "--check", "--json")
	var res engine.UpdateOutput
	if err != nil || json.Unmarshal([]byte(out), &res) != nil || res.Latest != "v99.0.0" || !res.UpdateAvailable {
		t.Errorf("update --check: %s (%v)", out, err)
	}
}

func TestUpdateStopsWhenReleasesCantBeRead(t *testing.T) {
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer releases.Close()
	privateReleases(t, releases.URL, "pt/private")
	t.Setenv("GH_TOKEN", "pt-token")

	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "settings", "set", "update.source-dir", t.TempDir())
	out, err := cli(t, cfg, "update", "--check", "--json")
	if err == nil || !strings.Contains(out, "404") || strings.Contains(out, "fetch tags") ||
		!strings.Contains(out, "does your GitHub account have access to pt/private") {
		t.Fatalf("update --check: %s (%v)", out, err)
	}
	cliFails(t, cfg, "", "update")
	out, _ = cli(t, cfg, "update", "progress", "--json")
	var p engine.UpdateProgress
	if json.Unmarshal([]byte(out), &p) != nil || p.State != "failed" || !strings.Contains(p.Error, "404") {
		t.Fatalf("update progress: %s", out)
	}
	if st := cliJSON[views.UpdateStatus](t, cfg, "update", "status"); st.Progress.State != "failed" || st.Progress.Text != p.Text || st.Badge != "" || !strings.Contains(st.CheckError, "404") {
		t.Fatalf("update status doesn't carry the progress: %+v", st)
	}
}

func releasesAt(t *testing.T, public bool, url, repo string) {
	t.Helper()
	origPublic, origWeb, origAPI, origRepo := product.PublicReleases, product.ReleaseWeb, product.ReleaseAPI, product.ReleaseRepo
	t.Cleanup(func() {
		product.PublicReleases, product.ReleaseWeb, product.ReleaseAPI, product.ReleaseRepo = origPublic, origWeb, origAPI, origRepo
	})
	product.PublicReleases, product.ReleaseRepo = public, repo
	if public {
		product.ReleaseWeb, product.ReleaseAPI = url, "http://127.0.0.1:1"
	} else {
		product.ReleaseAPI, product.ReleaseWeb = url, "http://127.0.0.1:1"
	}
}

func privateReleases(t *testing.T, url, repo string) { t.Helper(); releasesAt(t, false, url, repo) }

func TestAnAppWithNoReleasesYetLooksForNone(t *testing.T) {
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("asked for %s", r.URL)
		http.NotFound(w, r)
	}))
	defer releases.Close()
	privateReleases(t, releases.URL, "")
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	enginetest.Daemon(t, cfg)
	const why = "no releases to update from yet"
	cliFails(t, cfg, why, "update", "--check")
	cliFails(t, cfg, why, "update")
	if st := cliJSON[views.UpdateStatus](t, cfg, "update", "status"); !strings.Contains(st.AutomaticBlocked, why) || st.CheckedAt != nil || st.CheckError != "" || st.Progress.State != "none" {
		t.Fatalf("where updates stand: %+v", st)
	}
}

func TestUpdatePublicReleases(t *testing.T) {
	name, err := enginetest.AssetName("99.0.0")
	if err != nil {
		t.Skip(err)
	}
	var gone atomic.Bool
	publicReleases(t, "v99.0.0", name, &gone)
	t.Setenv("GH_TOKEN", "pt-token")
	swap(t, &engine.FindReleaseToken, func(context.Context, string, string) (string, []string) {
		t.Error("looked for a GitHub sign-in")
		return "", nil
	})
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if res := cliJSON[engine.UpdateOutput](t, cfg, "update", "--check"); res.Latest != "v99.0.0" || !res.UpdateAvailable || res.Note != engine.InstallNote {
		t.Errorf("update --check: %+v", res)
	}
	gone.Store(true)
	if out, err := cli(t, cfg, "update", "--check"); err == nil || !strings.Contains(out, "no public repository pt/public") || strings.Contains(out, "token") {
		t.Errorf("not found: %s (%v)", out, err)
	}
}

func TestUpdateAsksFirst(t *testing.T) {
	name, err := enginetest.AssetName("99.0.0")
	if err != nil {
		t.Skip(err)
	}
	publicReleases(t, "v99.0.0", name, nil)
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	run := func(terminal bool, answer string) (string, error) {
		swap(t, &askable, func() bool { return terminal })
		return cliIn(t, cfg, answer, "update", "--ask")
	}
	if out, err := run(false, ""); err == nil || !strings.Contains(out, "needs a terminal") {
		t.Errorf("no terminal: %s (%v)", out, err)
	}
	if out, err := run(true, "n\n"); err != nil || !strings.Contains(out, "v99.0.0 is available") || !strings.Contains(out, "Not updated.") {
		t.Errorf("answered no: %s (%v)", out, err)
	}
	if p := cliJSON[engine.UpdateProgress](t, cfg, "update", "progress"); p.State != "none" {
		t.Errorf("answering no started an update: %+v", p)
	}
	if out, err := run(true, "y\n"); err == nil || !strings.Contains(out, "Update to v99.0.0 failed") && !strings.Contains(out, "templates") {
		t.Errorf("answered yes: %s (%v)", out, err)
	}
}

func TestUpdateStatusNotes(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/pt/public/releases/tags/v2.0.0" {
			_, _ = w.Write([]byte(`{"tag_name":"v2.0.0","body":"- new things","html_url":"https://example.com/v2.0.0"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer gh.Close()
	name, err := enginetest.AssetName("2.0.0")
	if err != nil {
		t.Skip(err)
	}
	publicReleases(t, "v2.0.0", name, nil)
	product.ReleaseAPI = gh.URL
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	enginetest.Daemon(t, cfg)
	st := cliJSON[views.UpdateStatus](t, cfg, "update", "status")
	for deadline := time.Now().Add(10 * time.Second); st.CheckedAt == nil && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		st = cliJSON[views.UpdateStatus](t, cfg, "update", "status")
	}
	if st.Latest != "v2.0.0" || !st.Automatic || st.CheckError != "" || st.Progress.State == "installing" || st.Note != "v2.0.0 available" || st.Badge != "New" {
		t.Fatalf("update status: %+v", st)
	}
	if n := cliJSON[NotesOutput](t, cfg, "update", "notes", "v2.0.0"); n.Notes != "- new things" {
		t.Fatalf("update notes: %+v", n)
	}
	cliFails(t, cfg, "development build", "update", "notes")
}

func publicReleases(t *testing.T, tag, asset string, gone *atomic.Bool) {
	t.Helper()
	pages := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("%s was sent a token", r.URL.Path)
		}
		switch {
		case gone != nil && gone.Load():
			http.NotFound(w, r)
		case r.URL.Path == "/pt/public/releases/latest":
			http.Redirect(w, r, "/pt/public/releases/tag/"+tag, http.StatusFound)
		case r.URL.Path == "/pt/public/releases/download/"+tag+"/SHA256SUMS":
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  " + asset + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(pages.Close)
	releasesAt(t, true, pages.URL, "pt/public")
}
