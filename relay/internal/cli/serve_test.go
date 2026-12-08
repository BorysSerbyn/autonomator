package cli

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/sshkey"
)

// serve needs setup done; beyond this machine, it warns once; it stops with its context.
func TestServe(t *testing.T) {
	r := newRun(t)
	if code, out := r.do("serve"); code != 1 || !strings.Contains(out, "no "+r.app.Paths.Users()+", so no admin yet: run `autono-relay setup`") {
		t.Fatalf("%d %s", code, out)
	}
	var u auth.Users
	_ = u.SetPassword("me", auth.Admin, "correct horse battery")
	_ = u.Save(r.app.Paths.Users())
	if code, out := r.do("serve"); code != 1 || !strings.Contains(out, "no SSH key") {
		t.Fatalf("%d %s", code, out)
	}
	_, _ = sshkey.Ensure(r.app.Paths.Key())
	_ = config.Config{Listen: "0.0.0.0:0"}.Save(r.app.Paths.File())
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if code := r.app.Run(ctx, []string{"serve"}); code != 0 {
		t.Fatalf("%d %s", code, r.stderr.String())
	}
	if strings.Count(logged.String(), "without HTTPS in front of it") != 1 || !strings.Contains(logged.String(), "serving on http://") {
		t.Fatalf("%s", logged.String())
	}
}
