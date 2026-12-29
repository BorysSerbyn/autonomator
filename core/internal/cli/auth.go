package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newAuthCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "auth", Short: "Manage sign-in to MCP servers"}
	cmd.AddCommand(newAuthLoginCmd(), newAuthLogoutCmd(), newAuthStatusCmd())
	return cmd
}

type SignedInOutput struct {
	Name string `json:"name" desc:"Name is what was signed in to, or whose key was stored (else the command fails)."`
}

func newAuthLoginCmd() *cobra.Command {
	var browser, noBrowser bool
	var kind string
	cmd := &cobra.Command{
		Use: "login <server|provider|claude-code|" + edge.Noun + "|stream>",
		Short: "Sign in to a server (browser for remote servers; paste credentials for local ones; " +
			"a provider's name stores its API's key, optional unless it's Anthropic's; " +
			"`claude-code` stores a `claude setup-token` token, optional, and with --browser signs in to Claude Code itself; `codex` signs in to Codex itself; an " + edge.Noun + "'s (a program's) or stream's name " +
			"stores its secrets)",
		Long: "Signs in to a server. OAuth servers open the browser; on a server, or with --no-browser, the address " +
			"is printed instead, to open in a browser on any machine, and the address the browser ended on (or the " +
			"code it shows) is pasted back. Keys and tokens are pasted into the terminal " +
			"(or read from stdin), or with --browser entered on a local page that stores them straight in the " +
			"system's secret store (for frontends without a terminal).",
		Args: cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			p := newPrompt(cmd)
			if wantsJSON(cmd) {
				p.out = cmd.ErrOrStderr()
			}
			ui, err := newTerminalUI(p, browser, noBrowser)
			if err != nil {
				return err
			}
			signIns, err := own.SignIns()
			if err != nil {
				return err
			}
			x, stores := signIns.Find(args[0])
			if signsIn, itself := own.SignsItselfIn(args[0]); itself && (browser || !stores || x.Elsewhere != "") {
				if err := signsIn(cmd.Context(), cmd.ErrOrStderr()); err != nil {
					return fmt.Errorf("signing in to %s: %w", args[0], err)
				}
				return emit(cmd, SignedInOutput{Name: args[0]}, "Signed in to "+args[0]+".")
			}
			if kind == edge.EventNoun {
				kind = "program"
			}
			if stores && kind != "" && x.Kind != kind {
				return fmt.Errorf("%s is a %s sign-in, not %s", args[0], x.Kind, kind)
			}
			if err := signIns.Login(cmd.Context(), args[0], ui); err != nil || !wantsJSON(cmd) {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), SignedInOutput{Name: args[0]})
		}),
	}
	cmd.Flags().BoolVar(&browser, "browser", false, "enter keys and tokens on a local page in the browser instead of the terminal")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "print the sign-in address instead of opening it, and paste back where the browser ended up")
	cmd.Flags().StringVar(&kind, "kind", "", "the kind of sign-in the name names (program or stream for their own secrets): checked against it")
	cmd.MarkFlagsMutuallyExclusive("browser", "no-browser")
	jsonFlag(cmd.Flags(), SignedInOutput{})
	return cmd
}

type terminalUI struct {
	*prompt
	browser   bool
	noBrowser bool
}

func newTerminalUI(p *prompt, browser, noBrowser bool) (*terminalUI, error) {
	if browser && product.Server() {
		return nil, errors.New("a server has no browser: keys are pasted here")
	}
	return &terminalUI{prompt: p, browser: browser, noBrowser: noBrowser || product.Server()}, nil
}

func (t *terminalUI) Secret(ctx context.Context, _, label string) (string, error) {
	if t.browser {
		return secretPage(ctx, label, func(url string) (func(), error) {
			t.Say("Enter %s in your browser:\n  %s", label, url)
			if err := browser.Open(url); err != nil {
				t.Say("(open that link yourself)")
			}
			return func() {}, nil
		})
	}
	fmt.Fprintf(t.out, "Paste %s and press Enter: ", label)
	return t.readLine()
}

func (t *terminalUI) readLine() (string, error) {
	line, err := t.in.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return line, nil
}

func (t *terminalUI) SignIn(_ context.Context, server, url string) (string, error) {
	if t.noBrowser {
		t.Say("Sign in to %s: open this address in a browser on any machine:\n  %s", server, url)
		fmt.Fprint(t.out, "Then paste the address the browser ended on (it may not load), or the code it shows, and press Enter: ")
		return t.readLine()
	}
	t.Say("Sign in to %s in your browser:\n  %s", server, url)
	if err := browser.Open(url); err != nil {
		t.Say("(open that link yourself)")
	}
	return "", nil
}

func (t *terminalUI) Say(format string, args ...any) { fmt.Fprintf(t.out, format+"\n", args...) }

func newAuthLogoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout <server|provider|claude-code|" + edge.Noun + "|stream>",
		Short: "Forget a server's stored credentials",
		Args:  cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(_ *cobra.Command, own *engine.CommandsOwn, args []string) error {
			return logout(own, args[0])
		}),
	}
}

func logout(own *engine.CommandsOwn, name string) error {
	signIns, err := own.SignIns()
	if err != nil {
		return err
	}
	s, ok := signIns.Find(name)
	if !ok {
		return fmt.Errorf("unknown server %q", name)
	}
	return signIns.Forget(s)
}

func newAuthStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "status",
		Annotations: readOnly(),
		Short:       "Show which servers have credentials stored",
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			facts, err := client.SignInViews()
			if err != nil {
				return err
			}
			rows := views.SignIns(facts)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			for _, r := range rows {
				state := "signed in"
				switch {
				case r.Unreadable != "":
					state = r.Unreadable
				case !r.SignedIn:
					state = "NOT signed in (" + r.Fix + ")"
				}
				if r.AccountOf != "" {
					state += " (an account of " + r.AccountOf + ")"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%-10s %-7s %s\n", r.Name, r.Kind, state)
			}
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), []views.SignInView{})
	return cmd
}
