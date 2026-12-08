package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/sshkey"
)

func (a *App) setup(ctx context.Context, p config.Paths, _ []string) error {
	cfg, err := config.Load(p.File())
	if err != nil {
		return err
	}
	public, err := sshkey.Ensure(p.Key())
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "The relay's SSH key: %s\n", public)
	for {
		if cfg.Listen, err = a.ask(ctx, "The address to serve on", cfg.Listen); err != nil {
			return err
		}
		if _, _, err := net.SplitHostPort(cfg.Listen); err == nil {
			break
		}
		fmt.Fprintln(a.Stdout, "That isn't an address: give a host and a port, as 127.0.0.1:8470.")
	}
	if warning := config.ListenWarning(cfg.Listen); warning != "" {
		fmt.Fprintln(a.Stderr, "Warning:", warning)
	}
	if err := cfg.Save(p.File()); err != nil {
		return err
	}
	if err := a.setupAdmin(ctx, p); err != nil {
		return err
	}
	for {
		name, err := a.ask(ctx, "Add a core: its name (none when done)", "")
		if err != nil || name == "" {
			break
		}
		destination, err := a.ask(ctx, "Its SSH destination (user@host)", "")
		if err != nil {
			return err
		}
		command, err := a.ask(ctx, "Its command", config.DefaultCommand)
		if err != nil {
			return err
		}
		if err := a.addRemote(ctx, p, []string{name, destination}, command); err != nil {
			fmt.Fprintln(a.Stdout, err)
		}
	}
	fmt.Fprintln(a.Stdout, "Set up. Next, start the relay: `autono-relay serve`, `docker compose up -d` or its systemd unit.")
	return nil
}

func (a *App) setupAdmin(ctx context.Context, p config.Paths) error {
	users, err := auth.LoadUsers(p.Users())
	if admin, ok := users.Admin(); ok {
		fmt.Fprintf(a.Stdout, "The admin is %s: `autono-relay password` changes the password.\n", admin.Name)
		return nil
	}
	if err != nil && !errors.Is(err, auth.ErrNoUsers) {
		return err
	}
	name, err := a.ask(ctx, "The admin's name", "admin")
	if err != nil {
		return err
	}
	password, err := a.newPassword(ctx)
	if err != nil {
		return err
	}
	if err := users.SetPassword(name, auth.Admin, password); err != nil {
		return err
	}
	return users.Save(p.Users())
}

func (a *App) password(ctx context.Context, p config.Paths, _ []string) error {
	users, err := auth.LoadUsers(p.Users())
	if err != nil {
		return err
	}
	admin, ok := users.Admin()
	if !ok {
		return auth.ErrNoUsers
	}
	password, err := a.newPassword(ctx)
	if err != nil {
		return err
	}
	if err := users.SetPassword(admin.Name, admin.Role, password); err != nil {
		return err
	}
	if err := users.Save(p.Users()); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Changed %s's password: every session has ended.\n", admin.Name)
	return nil
}

func (a *App) newPassword(ctx context.Context) (string, error) {
	for {
		password, err := a.secret(ctx, fmt.Sprintf("Password (at least %d characters): ", auth.MinPassword))
		if err != nil {
			return "", err
		}
		if len(password) < auth.MinPassword {
			fmt.Fprintf(a.Stdout, "It has %d characters: it needs at least %d.\n", len(password), auth.MinPassword)
			continue
		}
		again, err := a.secret(ctx, "The same password again: ")
		if err != nil {
			return "", err
		}
		if again == password {
			return password, nil
		}
		fmt.Fprintln(a.Stdout, "They differ: once more.")
	}
}

func (a *App) ask(ctx context.Context, question, answer string) (string, error) {
	if answer != "" {
		question += " [" + answer + "]"
	}
	fmt.Fprint(a.Stdout, question+": ")
	got, err := a.line(ctx)
	if got == "" {
		got = answer
	}
	return got, err
}

func (a *App) secret(ctx context.Context, prompt string) (string, error) {
	fmt.Fprint(a.Stdout, prompt)
	if f, ok := a.Stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			stty(f, "-echo")
			defer fmt.Fprintln(a.Stdout)
			defer stty(f, "echo")
		}
	}
	return a.line(ctx)
}

func stty(f *os.File, arg string) {
	cmd := exec.Command("stty", arg)
	cmd.Stdin = f
	_ = cmd.Run()
}

type read struct {
	line string
	err  error
}

func (a *App) line(ctx context.Context) (string, error) {
	if a.in == nil {
		a.in = bufio.NewReader(a.Stdin)
	}
	got := make(chan read, 1)
	go func() {
		s, err := a.in.ReadString('\n')
		if err != nil && s != "" {
			err = nil
		}
		got <- read{strings.TrimRight(s, "\r\n"), err}
	}()
	select {
	case r := <-got:
		return r.line, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
