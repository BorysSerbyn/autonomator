package cli

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/push"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/sshkey"
	"github.com/BorysSerbyn/autonomator/relay/internal/update"
	"github.com/BorysSerbyn/autonomator/relay/internal/web"
)

func (a *App) serve(ctx context.Context, p config.Paths, _ []string) error {
	cfg, err := config.Load(p.File())
	if err != nil {
		return err
	}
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
	s.Updates = &update.Checker{Releases: a.Releases, Current: a.Version}
	s.Push = pusher
	s.Cores = keeper.New(p, cfg.Remotes, func(r config.Remote) session.Transport { return a.Transport(p, r) }, s.Changed)
	s.Cores.Notify = func(ctx context.Context, m push.Message) {
		if r := pusher.Send(ctx, m); !pusher.Off {
			log.Printf("pushed %q: sent to %d, failed for %d, %d dropped", m.Title, r.Sent, r.Failed, r.Dropped)
		}
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	kept := make(chan struct{})
	go func() { s.Cores.Run(ctx); close(kept) }()
	go s.Updates.Run(ctx)
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	log.Printf("autono-relay %s serving on http://%s, reading %d cores", a.Version, listener.Addr(), len(cfg.Remotes))
	if pusher.Off {
		log.Print("push is off (push: false): notifications are followed but not sent")
	}
	err = srv.Serve(listener)
	cancel()
	<-kept
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
