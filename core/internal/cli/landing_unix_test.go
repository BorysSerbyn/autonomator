//go:build unix

package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestTheAppOpensOnItsLandingPageWhileItsInstalled(t *testing.T) {
	enginetest.UsePlanUsage(t)
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	connectClaude(t, cfg)
	useTemplates(t, map[string]string{
		"work/counts/template.yaml": "description: Counts\n",
		"work/counts/program.yaml":  "executable: ./run\nwrites: false\nschedule: \"0 3 1 1 *\"\n",
		"work/counts/run":           "#!/bin/sh\ntrue\n",
	})
	swap(t, &product.Pages, []product.Page{{ID: "work", Title: "Work", Icon: "clock", Templates: []string{"work/counts"}}})
	swap(t, &product.Landing, "work")
	enginetest.Daemon(t, cfg)

	r, w := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	done := make(chan struct{})
	go func() {
		root := NewRoot()
		root.SetOut(w)
		root.SetErr(io.Discard)
		root.SetArgs([]string{"--config", cfg, "setup", "--watch"})
		_ = root.ExecuteContext(ctx)
		_ = w.Close()
		close(done)
	}()
	lines := bufio.NewScanner(r)
	opensOn := func(want runstatus.Target) {
		t.Helper()
		for is := (runstatus.Target{}); is != want; {
			if !lines.Scan() {
				t.Fatalf("followed, it never opens on %+v, last: %s", want, lines.Text())
			}
			var said views.SetupOutput
			must(t, json.Unmarshal(lines.Bytes(), &said))
			is = said.Open
		}
		if is := cliJSON[views.SetupOutput](t, cfg, "setup").Open; is != want {
			t.Fatalf("asked, it opens on %+v, not %+v", is, want)
		}
	}
	opensOn(runstatus.Target{Action: "show-app"})
	mustCLI(t, cfg, "pages", "install", "work")
	opensOn(runstatus.Target{Action: "show-setup"})
	mustCLI(t, cfg, "automations", "trust", "counts", "--yes")
	opensOn(runstatus.Target{Action: "show-page", Page: "work"})
	mustCLI(t, cfg, "pages", "uninstall", "work")
	opensOn(runstatus.Target{Action: "show-app"})
	cancel()
	go func() { _, _ = io.Copy(io.Discard, r) }()
	<-done
}
