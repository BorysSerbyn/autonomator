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
	sumsName   = "SHA256SUMS"
	binaryName = "autono-relay"
	maxSums    = 1 << 16
	maxArchive = 128 << 20
)

var releaseHosts = []string{"objects.githubusercontent.com", "release-assets.githubusercontent.com", "github-releases.githubusercontent.com"}

var errNotGenuine = errors.New("not installing it")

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

func (c *Checker) stage(ctx context.Context, version string) error {
	name, err := c.asset(version)
	if err != nil {
		return err
	}
	if err := writable(c.Dir); err != nil {
		return fmt.Errorf("its state folder can't hold it (%w)", err)
	}
	want, err := c.sum(ctx, version, name)
	if err != nil {
		return err
	}
	archive, err := c.download(ctx, version, name)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(archive) }()
	if err := matches(archive, name, want); err != nil {
		return err
	}
	bin, err := extract(archive, c.Dir)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	defer func() { _ = os.Remove(bin) }()
	if err := runs(ctx, bin, version); err != nil {
		return err
	}
	if err := os.Rename(archive, filepath.Join(c.Dir, name)); err != nil {
		return err
	}
	syncDir(c.Dir)
	c.discard(name)
	return nil
}

func (c *Checker) Prepare(ctx context.Context) (string, error) {
	if _, ok := parse(c.Current); !ok {
		return "", nil
	}
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		return "", nil
	}
	name, version := "", ""
	for _, e := range entries {
		v, ok := c.stagedVersion(e.Name())
		if ok && c.Auto && name == "" && Newer(c.Current, "v"+v) {
			name, version = e.Name(), v
		}
	}
	c.discard(name)
	if name == "" {
		return "", nil
	}
	archive := filepath.Join(c.Dir, name)
	want, err := c.sum(ctx, version, name)
	if err == nil {
		err = matches(archive, name, want)
	}
	if errors.Is(err, errNotGenuine) {
		_ = os.Remove(archive)
	}
	if err != nil {
		return "", err
	}
	bin, err := extract(archive, c.Dir)
	if err != nil {
		_ = os.Remove(archive)
		return "", fmt.Errorf("%s: %w", name, err)
	}
	defer func() { _ = os.Remove(bin) }()
	if err := runs(ctx, bin, version); err != nil {
		_ = os.Remove(archive)
		return "", err
	}
	path := filepath.Join(c.Dir, binaryName)
	if err := os.Rename(bin, path); err != nil {
		return "", err
	}
	syncDir(c.Dir)
	return path, nil
}

func (c *Checker) discard(keep string) {
	entries, _ := os.ReadDir(c.Dir)
	for _, e := range entries {
		if e.Name() == keep || e.Name() == binaryName {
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
	n, err := io.Copy(w, io.LimitReader(res.Body, most+1))
	if err == nil && n > most {
		err = fmt.Errorf("%s: larger than expected", raw)
	}
	return err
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

func (c *Checker) download(ctx context.Context, version, name string) (string, error) {
	f, err := os.CreateTemp(c.Dir, "."+binaryName+"-download-")
	if err != nil {
		return "", err
	}
	err = c.fetch(ctx, c.downloadURL(version, name), f, maxArchive)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("download %s: %w", name, err)
	}
	return f.Name(), nil
}

func matches(path, name, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s: checksum mismatch (got %s, the release says %s): %w", name, got, want, errNotGenuine)
	}
	return nil
}

func extract(archive, dir string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", errors.New("no bin/" + binaryName + " in it")
		}
		if err != nil {
			return "", err
		}
		if h.Typeflag != tar.TypeReg || inArchive(h.Name) != "bin/"+binaryName {
			continue
		}
		return write(dir, tr)
	}
}

func inArchive(name string) string {
	parts := strings.Split(strings.Trim(name, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	return strings.Join(parts[len(parts)-2:], "/")
}

func write(dir string, r io.Reader) (string, error) {
	out, err := os.CreateTemp(dir, "."+binaryName+"-")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(r, maxArchive+1))
	if err == nil && n > maxArchive {
		err = errors.New(binaryName + " is larger than expected")
	}
	if err == nil {
		err = out.Chmod(0o755)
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
