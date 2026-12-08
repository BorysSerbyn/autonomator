package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		current, tag string
		want         bool
	}{
		{"6.2.0", "v6.2.1", true}, {"6.2.0", "v6.10.0", true}, {"6.2.0", "v6.2.0", false}, {"6.2.1", "v6.2.0", false},
		{"6.2.1-dev+abc", "v6.2.0", false}, {"6.2.1-dev+abc", "v6.2.1", false}, {"6.2.1-dev+abc", "v6.3.0", true},
		{"6.2.0", "v6.3.0-rc1", false}, {"dev", "v9.0.0", false}, {"6.2.0", "nightly", false},
	} {
		if got := Newer(c.current, c.tag); got != c.want {
			t.Errorf("Newer(%s, %s) = %v", c.current, c.tag, got)
		}
	}
}

// The latest release is the tag /releases/latest redirects to; nothing more is fetched.
func TestCheck(t *testing.T) {
	tag, asked := "v6.3.0", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/owner/repo/releases/latest" {
			t.Errorf("asked %s", r.URL.Path)
		}
		if tag == "" {
			http.Redirect(w, r, "/owner/repo/releases", http.StatusFound)
			return
		}
		http.Redirect(w, r, "/owner/repo/releases/tag/"+tag, http.StatusFound)
	}))
	defer srv.Close()
	c := &Checker{Releases: srv.URL + "/owner/repo", Current: "6.2.0"}
	if err := c.Check(context.Background()); err != nil || c.Available() != "6.3.0" {
		t.Fatalf("%q %v", c.Available(), err)
	}
	tag = "v6.2.0"
	if err := c.Check(context.Background()); err != nil || c.Available() != "" {
		t.Fatalf("%q %v", c.Available(), err)
	}
	tag = ""
	if err := c.Check(context.Background()); err != nil || c.Available() != "" || asked != 3 {
		t.Fatalf("%q %v %d", c.Available(), err, asked)
	}
	var none *Checker
	if none.Available() != "" {
		t.Fatal("a nil checker")
	}
}
