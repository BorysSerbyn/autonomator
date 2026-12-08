// Package update checks the release for a newer relay. It never installs
// one: `install.sh --relay` does.
package update

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Every is how often the release is checked.
const Every = 24 * time.Hour

// Checker finds the latest release as a browser would: the tag GitHub's
// /releases/latest page redirects to (…/releases/tag/<tag>).
type Checker struct {
	// Releases is the repository's page, as https://github.com/<owner>/<repo>.
	Releases string
	Current  string
	Client   *http.Client
	mu       sync.Mutex
	newer    string
}

// Run checks now and every day until ctx ends; a development build (no
// release version) isn't checked.
func (c *Checker) Run(ctx context.Context) {
	if _, ok := parse(c.Current); !ok || c.Releases == "" {
		return
	}
	for {
		if err := c.Check(ctx); err != nil && ctx.Err() == nil {
			log.Printf("update check: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(Every):
		}
	}
}

// Check asks for the latest release once.
func (c *Checker) Check(ctx context.Context) error {
	client := *httpClient(c.Client)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(c.Releases, "/")+"/releases/latest", nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	_, tag, found := strings.Cut(res.Header.Get("Location"), "/releases/tag/")
	if !found {
		return nil
	}
	newer := ""
	if Newer(c.Current, tag) {
		newer = strings.TrimPrefix(tag, "v")
	}
	c.mu.Lock()
	c.newer = newer
	c.mu.Unlock()
	return nil
}

func httpClient(c *http.Client) *http.Client {
	if c == nil {
		return &http.Client{Timeout: 30 * time.Second}
	}
	return c
}

// Available is the newer release's version, or "".
func (c *Checker) Available() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.newer
}

// Newer is whether tag (vX.Y.Z) is a release after current (X.Y.Z, or a
// development build X.Y.Z-dev+… made before X.Y.Z).
func Newer(current, tag string) bool {
	cur, ok := parse(current)
	rel, relOK := parse(strings.TrimPrefix(tag, "v"))
	if !ok || !relOK || strings.Contains(tag, "-") {
		return false
	}
	for i := range cur {
		if rel[i] != cur[i] {
			return rel[i] > cur[i]
		}
	}
	return false
}

func parse(version string) ([3]int, bool) {
	var v [3]int
	core, _, _ := strings.Cut(version, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}
