// Package cli is autono-relay's commands.
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
)

// App is autono-relay, run with its arguments.
type App struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Version        string
	Paths          config.Paths
	// Transport reaches a core: the system's ssh, but for tests.
	Transport func(config.Paths, config.Remote) session.Transport
	// Releases is the repository's page whose releases serve checks for a newer relay (none when empty).
	Releases string
	in       *bufio.Reader
}

// SSH is the transport through the system's ssh, with the relay's own key and known_hosts.
func SSH(p config.Paths, r config.Remote) session.Transport {
	return session.SSH{Key: p.Key(), KnownHosts: p.KnownHosts(), Destination: r.Destination, Command: r.Command}
}

type command struct {
	name, args, summary string
	least, most         int
	flags               func(*flag.FlagSet)
	run                 func(a *App, ctx context.Context, p config.Paths, args []string) error
}

func (a *App) commands() []command {
	var keyCommand, remoteCommand string
	return []command{
		{name: "remotes add", args: "<name> <destination> [--command <path>]", summary: "Add a core, once its session is read-only", least: 2, most: 2,
			flags: func(fs *flag.FlagSet) {
				fs.StringVar(&remoteCommand, "command", config.DefaultCommand, "the core's command on it")
			},
			run: func(a *App, ctx context.Context, p config.Paths, args []string) error {
				return a.addRemote(ctx, p, args, remoteCommand)
			}},
		{name: "remotes remove", args: "<name>", summary: "Remove a core, and what the relay kept of it", least: 1, most: 1, run: (*App).removeRemote},
		{name: "remotes list", summary: "List the cores, as last seen", run: (*App).listRemotes},
		{name: "remotes check", args: "[<name>]", summary: "Connect to each core (or one) and say how it went", most: 1, run: (*App).checkRemotes},
		{name: "serve", summary: "Serve the web app and its API, reading every core", run: (*App).serve},
		{name: "setup", summary: "Set the relay up: its key, its address, its admin and its cores", run: (*App).setup},
		{name: "password", summary: "Change the admin's password, ending every session", run: (*App).password},
		{name: "key", args: "[--command <path>]", summary: "Print the relay's public key and the authorized_keys line a core needs",
			flags: func(fs *flag.FlagSet) {
				fs.StringVar(&keyCommand, "command", config.DefaultCommand, "the core's command")
			},
			run: func(a *App, _ context.Context, p config.Paths, _ []string) error { return a.key(p, keyCommand) }},
		{name: "version", summary: "Print the relay's version", run: func(a *App, _ context.Context, _ config.Paths, _ []string) error {
			fmt.Fprintln(a.Stdout, a.Version)
			return nil
		}},
	}
}

// Run runs a command, returning its exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	err := a.run(ctx, args)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 2
	}
	fmt.Fprintln(a.Stderr, "Error:", err)
	return 1
}

func (a *App) run(ctx context.Context, args []string) error {
	cmds := a.commands()
	i := slices.IndexFunc(cmds, func(c command) bool {
		words := strings.Fields(c.name)
		return len(args) >= len(words) && slices.Equal(args[:len(words)], words)
	})
	if i < 0 {
		a.usage(cmds)
		return flag.ErrHelp
	}
	c := cmds[i]
	fs := flag.NewFlagSet(c.name, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	p := a.Paths
	fs.StringVar(&p.Config, "config", p.Config, "the config folder (relay.yaml, users.json)")
	fs.StringVar(&p.State, "state", p.State, "the state folder (sessions, kept state, its SSH key and known_hosts)")
	if c.flags != nil {
		c.flags(fs)
	}
	fs.Usage = func() {
		fmt.Fprintf(a.Stderr, "Usage: autono-relay %s %s\n\n%s\n\n", c.name, c.args, c.summary)
		fs.PrintDefaults()
	}
	rest, err := parse(fs, args[len(strings.Fields(c.name)):])
	if err != nil {
		return err
	}
	if len(rest) < c.least || len(rest) > c.most {
		fs.Usage()
		return flag.ErrHelp
	}
	return c.run(a, ctx, p, rest)
}

func (a *App) usage(cmds []command) {
	fmt.Fprintln(a.Stderr, "Usage: autono-relay <command> [--config <dir>] [--state <dir>]\n\nCommands:")
	for _, c := range cmds {
		fmt.Fprintf(a.Stderr, "  %-16s %s\n", c.name, c.summary)
	}
}

func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional, args = append(positional, fs.Arg(0)), fs.Args()[1:]
	}
}
