package cli

import (
	"context"
	"errors"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/sshkey"
)

func (a *App) addRemote(ctx context.Context, p config.Paths, args []string, command string) error {
	name, destination := args[0], args[1]
	if err := config.CheckName(name); err != nil {
		return err
	}
	cfg, err := config.Load(p.File())
	if err != nil {
		return err
	}
	if _, ok := cfg.Remotes[name]; ok {
		return fmt.Errorf("there's already a core named %s", name)
	}
	public, err := sshkey.Ensure(p.Key())
	if err != nil {
		return err
	}
	r := config.Remote{Destination: destination, Command: command}
	hello, err := a.check(ctx, p, r, public)
	if err != nil {
		return fmt.Errorf("%s wasn't added: %w", name, err)
	}
	cfg.Remotes[name] = r
	if err := cfg.Save(p.File()); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Added %s: %s, read-only. A running relay shows it once restarted.\n", name, hello)
	return nil
}

// check connects to a core, saying what's needed when its session isn't read-only.
func (a *App) check(ctx context.Context, p config.Paths, r config.Remote, public string) (string, error) {
	c, err := session.Dial(ctx, a.Transport(p, r), nil)
	var notReadOnly *session.NotReadOnlyError
	switch {
	case errors.As(err, &notReadOnly):
		fmt.Fprintf(a.Stdout, "On %s, give the relay's key this line in ~/.ssh/authorized_keys (in place of any other for it):\n\n%s\n\n",
			r.Destination, sshkey.AuthorizedKeysLine(r.Command, public))
		return "", err
	case errors.Is(err, session.ErrUnreachable):
		key := "autono-relay key"
		if r.Command != config.DefaultCommand {
			key += " --command " + session.ShellWord(r.Command)
		}
		return "", fmt.Errorf("%w (`%s` prints the authorized_keys line it needs)", err, key)
	case err != nil:
		return "", err
	}
	_ = c.Close()
	return fmt.Sprintf("%s %s on %s", c.Hello.App, c.Hello.Version, c.Hello.OS), nil
}

func (a *App) removeRemote(_ context.Context, p config.Paths, args []string) error {
	cfg, err := config.Load(p.File())
	if err != nil {
		return err
	}
	if _, ok := cfg.Remotes[args[0]]; !ok {
		return fmt.Errorf("no core named %s", args[0])
	}
	delete(cfg.Remotes, args[0])
	if err := cfg.Save(p.File()); err != nil {
		return err
	}
	if err := keeper.Forget(p, args[0]); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Removed %s. A running relay stops showing it once restarted.\n", args[0])
	return nil
}

func (a *App) listRemotes(_ context.Context, p config.Paths, _ []string) error {
	cfg, err := config.Load(p.File())
	if err != nil {
		return err
	}
	if len(cfg.Remotes) == 0 {
		fmt.Fprintln(a.Stdout, "No cores: add one with `autono-relay remotes add <name> <destination>`.")
		return nil
	}
	w := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tDESTINATION\tCOMMAND\tSTATE\tLAST SEEN")
	for _, name := range cfg.Names() {
		r, kept := cfg.Remotes[name], keeper.Load(p, name)
		state, seen := kept.State, "never"
		if state == "" {
			state = "-"
		}
		if kept.LastSeen != nil {
			seen = kept.LastSeen.Local().Format(time.DateTime)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", name, r.Destination, r.Command, state, seen)
	}
	return w.Flush()
}

func (a *App) checkRemotes(ctx context.Context, p config.Paths, args []string) error {
	cfg, err := config.Load(p.File())
	if err != nil {
		return err
	}
	names := cfg.Names()
	if len(args) == 1 {
		if _, ok := cfg.Remotes[args[0]]; !ok {
			return fmt.Errorf("no core named %s", args[0])
		}
		names = args
	}
	public, err := sshkey.Ensure(p.Key())
	if err != nil {
		return err
	}
	failed := 0
	for _, name := range names {
		hello, err := a.check(ctx, p, cfg.Remotes[name], public)
		if err != nil {
			failed++
			fmt.Fprintf(a.Stdout, "%s: %v\n", name, err)
			continue
		}
		fmt.Fprintf(a.Stdout, "%s: %s, read-only\n", name, hello)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d cores failed the check", failed, len(names))
	}
	return nil
}

func (a *App) key(p config.Paths, command string) error {
	public, err := sshkey.Ensure(p.Key())
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "%s\n\nOn each core, in ~/.ssh/authorized_keys:\n%s\n", public, sshkey.AuthorizedKeysLine(command, public))
	return nil
}
