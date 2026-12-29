package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
	"github.com/BorysSerbyn/autonomator/relay/internal/sshkey"
	"github.com/BorysSerbyn/autonomator/relay/internal/update"
	"github.com/BorysSerbyn/autonomator/relay/internal/web"
)

func (a *App) serve(ctx context.Context, p config.Paths, _ []string) error {
	cfg, err := config.Load(p.File())
	if err != nil {
		return err
	}
	updates := &update.Checker{Releases: a.Releases, Current: a.Version, Client: a.Client, Auto: cfg.AutoUpdating(), Dir: p.Updates(), Platform: a.Platform}
	if os.Getenv(handedOff) == "" {
		if next := a.prepare(ctx, updates); next != nil {
			updates.Fail(a.handOff(next))
		}
	}
	healthy := time.AfterFunc(cmp.Or(a.Healthy, time.Minute), updates.Healthy)
	defer healthy.Stop()
	if _, err := auth.LoadUsers(p.Users()); err != nil {
		return err
	}
	if _, err := sshkey.Public(p.Key()); err != nil {
		return fmt.Errorf("no SSH key: run `autono-relay setup` (%w)", err)
	}
	pusher, err := push.New(p, cfg)
	if err != nil {
		return fmt.Errorf("push: %w", err)
	}
	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	if warning := config.ListenWarning(cfg.Listen); warning != "" {
		log.Print("Warning: ", warning)
	}
	proxies, err := cfg.TrustedProxies()
	if err != nil {
		return err
	}
	s := &web.Server{Proxies: proxies, Users: p.Users(), Sessions: auth.OpenSessions(p.Sessions(), p.Users()), Backoff: auth.NewBackoff()}
	s.Updates = updates
	s.Push = pusher
	s.Cores = keeper.New(p, cfg.Remotes, func(r config.Remote) serve.Transport { return a.Transport(p, r) }, s.Changed)
	var sending gate
	s.Cores.Evaluated = s.Evaluated
	s.Cores.Notify = func(ctx context.Context, m push.Message) bool {
		return sending.do(ctx, func() {
			if r := pusher.Send(ctx, m); !pusher.Off {
				log.Printf("pushed %q: sent to %d, failed for %d, %d dropped", m.Title, r.Sent, r.Failed, r.Dropped)
			}
		})
	}
	restart := make(chan *update.Ready, 1)
	updates.Staged = func(ctx context.Context) {
		if next := a.prepare(ctx, updates); next != nil {
			select {
			case restart <- next:
			default:
			}
		}
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	kept := make(chan struct{})
	go func() { s.Cores.Run(ctx); close(kept) }()
	go updates.Run(ctx)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	log.Printf("autono-relay %s serving on http://%s, reading %d cores", a.Version, listener.Addr(), len(cfg.Remotes))
	if pusher.Off {
		log.Print("push is off (push: false): notifications are followed but not sent")
	}
	var next *update.Ready
	select {
	case err = <-served:
	case <-ctx.Done():
		if os.Getenv(handedOff) != "" {
			updates.Healthy()
		}
		_ = srv.Close()
		err = <-served
	case next = <-restart:
		sending.close()
		_ = srv.Close()
		err = <-served
	}
	cancel()
	<-kept
	if next != nil {
		return a.handOff(next)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

const handedOff = "AUTONO_RELAY_HANDED_OFF"

func (a *App) prepare(ctx context.Context, updates *update.Checker) *update.Ready {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	next, err := updates.Prepare(ctx)
	updates.Fail(err)
	return next
}

func (a *App) handOff(next *update.Ready) error {
	if a.Exec == nil {
		return errors.New("this build can't start another")
	}
	log.Printf("autono-relay %s hands off to %s, the update it installed", a.Version, next.Version)
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, handedOff+"=") })
	return next.Exec(func(path string) error {
		if err := a.Exec(path, append(env, handedOff+"="+a.Version)); err != nil {
			return fmt.Errorf("start autono-relay %s: %w", next.Version, err)
		}
		return nil
	})
}

type gate struct {
	mu      sync.Mutex
	closed  bool
	sending sync.WaitGroup
}

func (g *gate) do(ctx context.Context, send func()) bool {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		<-ctx.Done()
		return false
	}
	g.sending.Add(1)
	g.mu.Unlock()
	defer g.sending.Done()
	send()
	return ctx.Err() == nil
}

func (g *gate) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.sending.Wait()
}
