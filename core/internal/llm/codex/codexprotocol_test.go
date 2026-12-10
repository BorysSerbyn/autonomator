package codex

import (
	"strings"
	"testing"
)

func TestCodexLoginProblem(t *testing.T) {
	p := Protocols.Newest()
	if args := strings.Join(p.LoginStatusArgs(), " "); !strings.HasSuffix(args, "login status") {
		t.Errorf("args %q", args)
	}
	for _, c := range []struct {
		out  string
		ok   bool
		want string
	}{{"Logged in using ChatGPT\n", true, ""}, {"Not logged in\n", false, "Not logged in"}, {"", false, "not signed in"}} {
		if got := p.LoginProblem(c.out, c.ok); got != c.want {
			t.Errorf("%q %v: %q, want %q", c.out, c.ok, got, c.want)
		}
	}
}
