package update

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
)

type fakeReleasePages struct {
	*httptest.Server
	mu       sync.Mutex
	tag      string
	files    map[string][]byte
	status   map[string]int
	renamed  map[string]string
	requests []string
}

func newFakeReleasePages(t *testing.T, tag string, files map[string][]byte) *fakeReleasePages {
	t.Helper()
	f := &fakeReleasePages{tag: tag, files: files, status: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests = append(f.requests, r.URL.Path)
		if h := r.Header.Get("Authorization"); h != "" {
			t.Errorf("%s was sent an Authorization header", r.URL.Path)
		}
		for name, vals := range r.Header {
			for _, v := range vals {
				if strings.Contains(v, "leaked") {
					t.Errorf("%s was sent a token in %s", r.URL.Path, name)
				}
			}
		}
		if code, ok := f.status[r.URL.Path]; ok {
			w.WriteHeader(code)
			return
		}
		for old, now := range f.renamed {
			if rest, ok := strings.CutPrefix(r.URL.Path, "/"+old+"/"); ok {
				http.Redirect(w, r, "/"+now+"/"+rest, http.StatusMovedPermanently)
				return
			}
		}
		switch path := r.URL.Path; {
		case path == "/o/r/releases/latest":
			if f.tag == "" {
				http.Redirect(w, r, "/o/r/releases", http.StatusFound)
				return
			}
			http.Redirect(w, r, "/o/r/releases/tag/"+f.tag, http.StatusFound)
		case strings.HasPrefix(path, "/o/r/releases/download/"+f.tag+"/") && f.tag != "":
			name := strings.TrimPrefix(path, "/o/r/releases/download/"+f.tag+"/")
			if _, ok := f.files[name]; !ok {
				http.NotFound(w, r)
				return
			}
			http.Redirect(w, r, "/storage/"+name, http.StatusFound)
		case strings.HasPrefix(path, "/storage/"):
			_, _ = w.Write(f.files[strings.TrimPrefix(path, "/storage/")])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeReleasePages) locked(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func noSignIn(t *testing.T) {
	t.Helper()
	orig := gh
	gh = func(_ context.Context, args ...string) ([]byte, error) {
		t.Errorf("gh %s was run", strings.Join(args, " "))
		return nil, errors.New("no gh in tests")
	}
	if runtime.GOOS == "windows" {
		t.Cleanup(func() { gh = orig })
		return
	}
	dir := t.TempDir()
	ran := filepath.Join(dir, "gh-ran")
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho \"$@\" >> '"+ran+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TOKEN", "leaked-gh-token")
	t.Setenv("GITHUB_TOKEN", "leaked-github-token")
	t.Cleanup(func() {
		gh = orig
		if b, err := os.ReadFile(ran); err == nil {
			t.Errorf("gh was run: %s", b)
		}
	})
}

var signInWords = regexp.MustCompile(`(?i)\bgh\b|token|sign[- ]?in|signed in|auth`)

func checkNoSignIn(t *testing.T, err error) {
	t.Helper()
	if err != nil && signInWords.MatchString(err.Error()) {
		t.Errorf("error mentions signing in: %v", err)
	}
}

func TestPublicReleases(t *testing.T) {
	noSignIn(t)
	ctx := context.Background()
	good := []byte("the artifact")
	files := map[string][]byte{
		"a-1.2.0-macos.zip": good,
		"install.sh":        []byte("#!/bin/sh"),
		SumsName:            []byte(sha(good) + "  a-1.2.0-macos.zip\n" + sha([]byte("#!/bin/sh")) + " *install.sh\n"),
	}
	srv := newFakeReleasePages(t, "v1.2.0", files)
	s := Source{Web: srv.URL + "/", Repo: "o/r", Token: "leaked-field-token", API: "http://127.0.0.1:1"}

	rel, err := s.Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range rel.Assets {
		names = append(names, a.Name)
	}
	if rel.Tag != "v1.2.0" || strings.Join(names, ",") != SumsName+",a-1.2.0-macos.zip,install.sh" {
		t.Fatalf("Latest = %s %v", rel.Tag, names)
	}
	path, err := s.Fetch(ctx, rel, "a-1.2.0-macos.zip", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != string(good) {
		t.Fatalf("saved %q", b)
	}
	srv.locked(func() {
		for _, p := range srv.requests {
			if strings.HasPrefix(p, "/repos/") {
				t.Errorf("the API was asked: %s", p)
			}
		}
	})

	_, err = s.Fetch(ctx, rel, "a-1.2.0-linux-arm64.tar.gz", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "has no a-1.2.0-linux-arm64.tar.gz") {
		t.Fatalf("missing file: %v", err)
	}
	checkNoSignIn(t, err)

	srv.locked(func() { files["a-1.2.0-macos.zip"] = []byte("swapped") })
	_, err = s.Fetch(ctx, rel, "a-1.2.0-macos.zip", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered: %v", err)
	}
	srv.locked(func() { files["a-1.2.0-macos.zip"] = good })
}

func TestPublicReleasesRenamedRepository(t *testing.T) {
	noSignIn(t)
	ctx := context.Background()
	good := []byte("the artifact")
	files := map[string][]byte{"a-1.2.0-macos.zip": good, SumsName: []byte(sha(good) + "  a-1.2.0-macos.zip\n")}
	srv := newFakeReleasePages(t, "v1.2.0", files)
	srv.locked(func() { srv.renamed = map[string]string{"o/old": "o/r", "x/older": "o/old"} })
	s := Source{Web: srv.URL, Repo: "x/older"}
	rel, err := s.Latest(ctx)
	if err != nil || rel.Tag != "v1.2.0" || len(rel.Assets) != 2 {
		t.Fatalf("Latest = %+v, %v", rel, err)
	}
	if _, err := s.Fetch(ctx, rel, "a-1.2.0-macos.zip", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	srv.locked(func() { srv.renamed = map[string]string{"o/a": "o/b", "o/b": "o/a"} })
	if _, err := (Source{Web: srv.URL, Repo: "o/a"}).Latest(ctx); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("a redirect loop: %v", err)
	}
}

func TestPublicReleasesErrors(t *testing.T) {
	noSignIn(t)
	ctx := context.Background()
	sums := map[string][]byte{SumsName: []byte(sha([]byte("x")) + "  a.zip\n"), "a.zip": []byte("x")}
	for _, tc := range []struct {
		name, tag string
		files     map[string][]byte
		status    map[string]int
		want      string
	}{
		{"no releases", "", nil, nil, ""},
		{"not a public repository", "v1.0.0", sums, map[string]int{"/o/r/releases/latest": 404}, "no public repository o/r"},
		{"no SHA256SUMS", "v1.0.0", map[string][]byte{"a.zip": []byte("x")}, nil, "has no SHA256SUMS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFakeReleasePages(t, tc.tag, tc.files)
			srv.locked(func() { srv.status = tc.status })
			rel, err := Source{Web: srv.URL, Repo: "o/r"}.Latest(ctx)
			if tc.want == "" {
				if err != nil || rel.Tag != "" {
					t.Fatalf("Latest = %+v, %v; want none", rel, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			checkNoSignIn(t, err)
		})
	}

	srv := newFakeReleasePages(t, "v1.0.0", sums)
	srv.Close()
	_, err := Source{Web: srv.URL, Repo: "o/r"}.Latest(ctx)
	if err == nil || !regexp.MustCompile(`^can't reach GitHub \(dial tcp \S+: connect: connection refused\)$`).MatchString(err.Error()) {
		t.Fatalf("unreachable: %v", err)
	}
	checkNoSignIn(t, err)
}

type failing struct{ why error }

func (f failing) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.why }

func TestWhyGitHubCantBeReachedIsSaidOnceAndWhole(t *testing.T) {
	expired := &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.Expired, Detail: "current time 2030-01-01T00:00:00Z is after 2027-01-01T00:00:00Z"}}
	for want, why := range map[string]error{
		"can't reach GitHub (looking up github.com: network is unreachable)": &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Name: "github.com", Server: "192.0.2.1:53",
			Err: "dial udp 192.0.2.1:53: connect: network is unreachable"}},
		"can't reach GitHub (no answer in time)":       context.DeadlineExceeded,
		"can't reach GitHub (" + expired.Error() + ")": expired,
		"can't reach GitHub (proxyconnect tcp: dial tcp 127.0.0.1:3128: connect: connection refused)": &net.OpError{Op: "proxyconnect", Net: "tcp",
			Err: errors.New("dial tcp 127.0.0.1:3128: connect: connection refused")},
	} {
		for _, src := range []Source{{Web: "https://github.com"}, {API: "https://api.github.com"}} {
			src.Repo, src.Client = "o/r", &http.Client{Transport: failing{why}}
			if _, err := src.Latest(t.Context()); err == nil || err.Error() != want {
				t.Errorf("%v, want %s", err, want)
			}
		}
	}
}
