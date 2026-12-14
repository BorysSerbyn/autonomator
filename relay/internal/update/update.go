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

const (
	Every        = 24 * time.Hour
	firstRetry   = time.Minute
	longestRetry = time.Hour
)

type Checker struct {
	Releases string
	Current  string
	Client   *http.Client
	Auto     bool
	Dir      string
	Platform string
	Limit    int64
	Staged   func(context.Context)
	After    func(time.Duration) <-chan time.Time
	mu       sync.Mutex
	newer    string
	problem  string
}

func (c *Checker) Run(ctx context.Context) {
	if _, ok := parse(c.Current); !ok || c.Releases == "" {
		return
	}
	after := c.After
	if after == nil {
		after = time.After
	}
	var retry time.Duration
	said := ""
	for {
		err := c.Check(ctx)
		if err != nil && ctx.Err() == nil && err.Error() != said {
			log.Printf("update check: %v", err)
			said = err.Error()
		}
		wait := Every
		if err != nil || c.Problem() != "" {
			retry = min(max(2*retry, firstRetry), longestRetry)
			wait = retry
		} else {
			retry, said = 0, ""
		}
		select {
		case <-ctx.Done():
			return
		case <-after(wait):
		}
	}
}

func (c *Checker) latest(ctx context.Context) (string, error) {
	client := *httpClient(c.Client)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(c.Releases, "/")+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	_ = res.Body.Close()
	_, tag, _ := strings.Cut(res.Header.Get("Location"), "/releases/tag/")
	return tag, nil
}

func (c *Checker) Check(ctx context.Context) error {
	tag, err := c.latest(ctx)
	if err != nil {
		return err
	}
	newer := ""
	if Newer(c.Current, tag) {
		newer = strings.TrimPrefix(tag, "v")
	}
	c.mu.Lock()
	c.newer = newer
	c.mu.Unlock()
	if newer == "" || !c.Auto {
		c.Fail(nil)
		return nil
	}
	if err := c.stage(ctx, newer); err != nil {
		c.Fail(err)
		return nil
	}
	c.Fail(nil)
	if c.Staged != nil {
		c.Staged(ctx)
	}
	return nil
}

func (c *Checker) Fail(err error) {
	problem := ""
	if err != nil {
		problem = err.Error()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if problem != "" && problem != c.problem {
		log.Printf("the relay can't update itself: %s", problem)
	}
	c.problem = problem
}

func (c *Checker) Problem() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.problem
}

func (c *Checker) Automatic() bool {
	return c != nil && c.Auto
}

func httpClient(c *http.Client) *http.Client {
	if c == nil {
		return &http.Client{Timeout: 30 * time.Second}
	}
	return c
}

func (c *Checker) Available() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.newer
}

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
