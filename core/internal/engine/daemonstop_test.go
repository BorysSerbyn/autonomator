package engine_test

import (
	"context"
	"io"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type untilStopped struct{ began, ended atomic.Int32 }

func (*untilStopped) Name() string { return "fake" }

func (b *untilStopped) Run(ctx context.Context, _ llm.Job) (*llm.Output, error) {
	b.began.Add(1)
	<-ctx.Done()
	b.ended.Add(1)
	return nil, ctx.Err()
}

func TestNothingRunsOnWhileAStopWaitsForAnMCPCall(t *testing.T) {
	for how, stops := range map[string]func(a *engine.CommandsOwn, stop func()){
		"asked to": func(_ *engine.CommandsOwn, stop func()) { stop() },
		"a newer version converted the data": func(a *engine.CommandsOwn, _ func()) {
			if err := os.WriteFile(a.Layout.Migrated(), []byte("1000"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _ = a.Status(t.Context(), engine.StatusQuery{Check: true})
		},
	} {
		t.Run(how, func(t *testing.T) {
			a := enginetest.Fixture(t, map[string]string{"first": "queue", "second": "queue"}, nil)
			model := &untilStopped{}
			enginetest.UseBackend(t, model)
			within := func(what string, is func() bool) {
				t.Helper()
				for deadline := time.Now().Add(10 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("never %s", what)
					}
				}
			}
			answered, waits, stopped := make(chan struct{}), make(chan struct{}), make(chan error, 1)
			ctx, stop := context.WithCancel(t.Context())
			t.Cleanup(stop)
			go func() {
				stopped <- engine.NewApp(a.Layout, enginetest.Secrets).Daemon(ctx, func(ctx context.Context, servesAt func(string)) error {
					servesAt("http://127.0.0.1:1/mcp")
					<-ctx.Done()
					close(waits)
					<-answered
					return nil
				})
			}()
			within("up", func() bool {
				s, err := a.Status(t.Context(), engine.StatusQuery{})
				return err == nil && s.ValidUntil != nil && s.Nodes[0].Says.String() != "Not checked yet"
			})
			runs := func(name string) {
				go func() { _, _ = a.RunByDaemon(t.Context(), engine.RunAsked{Name: name}, io.Discard) }()
			}
			runs("first")
			within("began the first", func() bool { return model.began.Load() == 1 })
			runs("second")
			within("queued the second", func() bool {
				v, err := a.HookView("second")
				return err == nil && v.LastRun != nil && v.LastRun.Outcome == runstatus.OutcomeQueued
			})
			stops(a, stop)
			<-waits
			within("ended the first while a call is open", func() bool { return model.ended.Load() == 1 })
			close(answered)
			if err := <-stopped; (err != nil) != (how != "asked to") {
				t.Fatalf("stopped with %v", err)
			}
			if n := model.began.Load(); n != 1 {
				t.Fatalf("%d runs began: what waited for its turn did as the daemon stopped", n)
			}
		})
	}
}
