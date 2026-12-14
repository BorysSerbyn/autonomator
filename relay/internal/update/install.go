package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	sumsName    = "SHA256SUMS"
	binaryName  = "autono-relay"
	attemptName = "attempt"
	badName     = "bad"
	maxSums     = 1 << 16
	maxArchive  = 128 << 20
)

var releaseHosts = []string{"objects.githubusercontent.com", "release-assets.githubusercontent.com", "github-releases.githubusercontent.com"}

var errNotGenuine = errors.New("not installing it")

type Ready struct {
	Version string
	dir     string
	file    *os.File
	sum     string
	limit   int64
}

func (r *Ready) Exec(run func(path string) error) error {
	defer func() { _ = r.file.Close() }()
	got, err := hashOf(context.Background(), io.NewSectionReader(r.file, 0, r.limit+1), r.limit)
	if err != nil {
		return err
	}
	if got != r.sum {
		return fmt.Errorf("%s changed after it was checked: %w", r.file.Name(), errNotGenuine)
	}
	path, err := execPath(r.file)
	if err != nil {
		return err
	}
	attempt := filepath.Join(r.dir, attemptName)
	if err := os.WriteFile(attempt, []byte(r.Version), 0o600); err != nil {
		return err
	}
	if err := run(path); err != nil {
		_ = os.Remove(attempt)
		return err
	}
	return nil
}

func (c *Checker) Healthy() {
	if c.Dir != "" {
		_ = os.Remove(filepath.Join(c.Dir, attemptName))
	}
}

func (c *Checker) limit() int64 {
	if c.Limit > 0 {
		return c.Limit
	}
	return maxArchive
}

func (c *Checker) platform() string {
	if c.Platform != "" {
		return c.Platform
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

func (c *Checker) asset(version string) (string, error) {
	if !strings.HasPrefix(c.platform(), "linux-") {
		return "", errors.New("releases have the relay only for Linux")
	}
	return binaryName + "-" + version + "-" + c.platform() + ".tar.gz", nil
}

func (c *Checker) stagedVersion(name string) (string, bool) {
	rest, ok := strings.CutPrefix(name, binaryName+"-")
	if !ok {
		return "", false
	}
	version, ok := strings.CutSuffix(rest, "-"+c.platform()+".tar.gz")
	if _, valid := parse(version); !ok || !valid || strings.Contains(version, "-") {
		return "", false
	}
	return version, true
}

func (c *Checker) marked(name string) string {
	b, err := readRegular(context.Background(), filepath.Join(c.Dir, name), 64)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (c *Checker) badError(version string) error {
	return fmt.Errorf("autono-relay %s didn't start here, so it stays on %s until a newer release (delete %s to try it again)", version, c.Current, filepath.Join(c.Dir, badName))
}

func (c *Checker) stage(ctx context.Context, version string) error {
	name, err := c.asset(version)
	if err != nil {
		return err
	}
	if c.marked(badName) == version {
		return c.badError(version)
	}
	if err := writable(c.Dir); err != nil {
		return fmt.Errorf("its state folder can't hold it (%w)", err)
	}
	want, err := c.sum(ctx, version, name)
	if err != nil {
		return err
	}
	var archive bytes.Buffer
	if err := c.fetch(ctx, c.downloadURL(version, name), &archive, c.limit()); err != nil {
		return fmt.Errorf("download %s: %w", name, err)
	}
	if err := matches(ctx, archive.Bytes(), name, want, c.limit()); err != nil {
		return err
	}
	bin, err := extract(archive.Bytes(), c.limit())
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	checking, err := writeTemp(c.Dir, bin, 0o755)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(checking) }()
	if err := runs(ctx, checking, version); err != nil {
		return err
	}
	staged, err := writeTemp(c.Dir, archive.Bytes(), 0o600)
	if err != nil {
		return err
	}
	if err := os.Rename(staged, filepath.Join(c.Dir, name)); err != nil {
		_ = os.Remove(staged)
		return err
	}
	syncDir(c.Dir)
	c.discard(name)
	return nil
}

func (c *Checker) Prepare(ctx context.Context) (*Ready, error) {
	if _, ok := parse(c.Current); !ok || c.Dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		return nil, nil
	}
	name, version := "", ""
	for _, e := range entries {
		if v, ok := c.stagedVersion(e.Name()); ok && (version == "" || Newer(version, "v"+v)) {
			name, version = e.Name(), v
		}
	}
	if !c.Auto || name == "" || !Newer(c.Current, "v"+version) || c.marked(badName) == version {
		c.discard("")
		return nil, nil
	}
	if c.marked(attemptName) == version {
		c.discard("")
		_ = os.Remove(filepath.Join(c.Dir, attemptName))
		_ = os.WriteFile(filepath.Join(c.Dir, badName), []byte(version), 0o600)
		return nil, c.badError(version)
	}
	c.discard(name)
	tag, err := c.latest(ctx)
	if err != nil {
		return nil, fmt.Errorf("the update ready in %s waits for the release to be checked: %w", c.Dir, err)
	}
	if tag != "v"+version {
		c.discard("")
		return nil, nil
	}
	want, err := c.sum(ctx, version, name)
	if err != nil {
		if errors.Is(err, errNotGenuine) {
			c.discard("")
		}
		return nil, err
	}
	ready, err := c.ready(ctx, name, version, want)
	if err != nil {
		c.discard("")
		return nil, err
	}
	return ready, nil
}

func (c *Checker) ready(ctx context.Context, name, version, want string) (*Ready, error) {
	archive, err := readRegular(ctx, filepath.Join(c.Dir, name), c.limit())
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", name, err, errNotGenuine)
	}
	if err := matches(ctx, archive, name, want, c.limit()); err != nil {
		return nil, err
	}
	bin, err := extract(archive, c.limit())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	temp, err := writeTemp(c.Dir, bin, 0o755)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(c.Dir, binaryName)
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return nil, err
	}
	syncDir(c.Dir)
	if err := runs(ctx, path, version); err != nil {
		return nil, err
	}
	f, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(bin)
	return &Ready{Version: version, dir: c.Dir, file: f, sum: hex.EncodeToString(sum[:]), limit: c.limit()}, nil
}

func (c *Checker) discard(keep string) {
	entries, _ := os.ReadDir(c.Dir)
	for _, e := range entries {
		if e.Name() == keep {
			continue
		}
		if _, ok := c.stagedVersion(e.Name()); ok || strings.HasPrefix(e.Name(), "."+binaryName+"-") {
			_ = os.Remove(filepath.Join(c.Dir, e.Name()))
		}
	}
}

func writable(dir string) error {
	if dir == "" {
		return errors.New("no state folder")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+binaryName+"-probe-")
	if err != nil {
		return err
	}
	_ = f.Close()
	return os.Remove(f.Name())
}

func openRegular(path string) (*os.File, error) {
	if info, err := os.Lstat(path); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, errors.New("not a regular file")
	}
	return f, nil
}

func readRegular(ctx context.Context, path string, most int64) ([]byte, error) {
	f, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var b bytes.Buffer
	if err := capped(ctx, &b, f, most); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func capped(ctx context.Context, w io.Writer, r io.Reader, most int64) error {
	n, err := io.Copy(w, io.LimitReader(ctxReader{ctx, r}, most+1))
	if err == nil && n > most {
		err = errors.New("larger than expected")
	}
	return err
}

func hashOf(ctx context.Context, r io.Reader, most int64) (string, error) {
	h := sha256.New()
	if err := capped(ctx, h, r, most); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (c *Checker) downloadURL(version, name string) string {
	return strings.TrimSuffix(c.Releases, "/") + "/releases/download/v" + url.PathEscape(version) + "/" + url.PathEscape(name)
}

func (c *Checker) fetch(ctx context.Context, raw string, w io.Writer, most int64) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return fmt.Errorf("%s isn't an https URL", raw)
	}
	allowed := append([]string{u.Hostname()}, releaseHosts...)
	client := http.Client{Timeout: 5 * time.Minute}
	if c.Client != nil {
		client = *c.Client
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("redirected too many times")
		}
		if req.URL.Scheme != "https" || !slices.Contains(allowed, req.URL.Hostname()) {
			return fmt.Errorf("redirected to %s://%s, not GitHub's release hosts", req.URL.Scheme, req.URL.Host)
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", raw, res.Status)
	}
	if err := capped(ctx, w, res.Body, most); err != nil {
		return fmt.Errorf("%s: %w", raw, err)
	}
	return nil
}

func (c *Checker) sum(ctx context.Context, version, name string) (string, error) {
	var sums bytes.Buffer
	if err := c.fetch(ctx, c.downloadURL(version, sumsName), &sums, maxSums); err != nil {
		return "", fmt.Errorf("release v%s's %s: %w", version, sumsName, err)
	}
	sc := bufio.NewScanner(&sums)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("release v%s's %s doesn't list %s: %w", version, sumsName, name, errNotGenuine)
}

func matches(ctx context.Context, archive []byte, name, want string, most int64) error {
	got, err := hashOf(ctx, bytes.NewReader(archive), most)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("%s: checksum mismatch (got %s, the release says %s): %w", name, got, want, errNotGenuine)
	}
	return nil
}

func extract(archive []byte, most int64) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("no bin/" + binaryName + " in it")
		}
		if err != nil {
			return nil, err
		}
		if !filepath.IsLocal(filepath.FromSlash(h.Name)) {
			return nil, fmt.Errorf("unsafe path %q: %w", h.Name, errNotGenuine)
		}
		parts := strings.Split(strings.Trim(h.Name, "/"), "/")
		if len(parts) < 2 || parts[len(parts)-2] != "bin" || parts[len(parts)-1] != binaryName {
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("its bin/%s isn't a regular file: %w", binaryName, errNotGenuine)
		}
		var b bytes.Buffer
		if err := capped(context.Background(), &b, tr, most); err != nil {
			return nil, fmt.Errorf("bin/%s: %w", binaryName, err)
		}
		return b.Bytes(), nil
	}
}

func writeTemp(dir string, b []byte, mode os.FileMode) (string, error) {
	out, err := os.CreateTemp(dir, "."+binaryName+"-")
	if err != nil {
		return "", err
	}
	_, err = out.Write(b)
	if err == nil {
		err = out.Chmod(mode)
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

func runs(ctx context.Context, bin, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out []byte
	var err error
	for range 3 {
		out, err = exec.CommandContext(ctx, bin, "version").Output()
		if !errors.Is(err, syscall.ETXTBSY) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		return fmt.Errorf("the downloaded relay doesn't run here: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != version {
		return fmt.Errorf("the downloaded relay says it's %q, not %s: %w", got, version, errNotGenuine)
	}
	return nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
