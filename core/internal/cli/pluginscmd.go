package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newPluginsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "plugins", Short: "Plugins (MCP servers) " + edge.Nouns + " can use"}
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List the installed plugins (MCP servers)",
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			facts, err := client.PluginViews()
			if err != nil {
				return err
			}
			rows := views.Plugins(facts)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tKIND\tDESCRIPTION")
			for _, r := range rows {
				desc := r.Description
				if r.AccountOf != "" {
					desc = "(an account of " + r.AccountOf + ") " + desc
				}
				if !r.Trusted {
					desc = "(not trusted) " + desc
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\n", r.Name, r.Kind, desc)
			}
			return tw.Flush()
		}),
	}
	jsonFlag(list.Flags(), []views.PluginView{})
	cmd.AddCommand(mcpTool(list), newPluginsAddCmd(), newPluginsRemoveCmd(), newPluginsCheckCmd(), newPluginsTrustCmd())
	return cmd
}

type PluginChange struct {
	views.PluginView
	SignIn string         `json:"signIn,omitempty" desc:"SignIn is the command that signs in to it, when it needs credentials."`
	Trial  *plugins.Trial `json:"trial,omitempty" desc:"Trial is what trying it found (adds only)."`
}

func newPluginsAddCmd() *cobra.Command {
	var spec mcp.ServerSpec
	var env, headers, perms []string
	var dir, accountOf, description string
	var replace bool
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Add an MCP server " + edge.Nouns + " can use, after trying it (this starts the server)",
		Long: "Adds a remote (--url) or local (--command) MCP server under <name>, or installs a plugin folder " +
			"(--dir: an MCP server with a plugin.yaml giving its command, args, env and description; the folder is " +
			"copied into the app). Each is a folder of the app's, plugins/<name>/plugin.yaml; adding one here trusts it as it is. First it tries the server: starts it, does the MCP handshake and checks its " +
			"tools; if that fails nothing is added. This runs the server's code. A plugin that runs a file of its own folder must " +
			"declare annotations (readOnlyHint). A server that needs credentials is tried as far as it can be; " +
			"sign in with `auth login <name>`, then `plugins check <name>`. Secrets are referenced as {key} in " +
			"--header/--env values (or the manifest's env), never given here. " + edge.Titles + " use it by listing <name> " +
			"in autonomator.servers. With --account-of <plugin>, <name> is instead another account of that plugin: " +
			"the same server under its own name, with credentials of its own " +
			"(`auth login <name>`). How to add one, or write your own: `" + product.Command + " guide plugins`.",
		Example: "  " + product.Command + " plugins add notion --url https://mcp.notion.com/mcp\n" +
			"  " + product.Command + " plugins add weather --dir ./weather-mcp\n" +
			"  " + product.Command + " plugins add acme --url https://mcp.acme.dev --auth headers --header 'Authorization=Bearer {acme-key}'\n" +
			"  " + product.Command + " plugins add files --command npx --arg -y --arg @modelcontextprotocol/server-filesystem --arg ~/notes\n" +
			"  " + product.Command + " plugins add notion-work --account-of notion",
		Args: cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			var err error
			name := args[0]
			var added engine.PluginAdded
			switch {
			case accountOf != "":
				if countSet(cmd, "url", "command", "arg", "env", "auth", "transport", "header", "scope", "dir", "description", "permission", "replace") > 0 {
					return errors.New("--account-of takes everything from the plugin it's an account of; don't combine it with other flags")
				}
				source, err := plugins.AccountSource(accountOf)
				if err != nil {
					return err
				}
				if added, err = own.AddPlugin(cmd.Context(), name, source, false, cmd.ErrOrStderr()); err != nil {
					return err
				}
				out := PluginChange{PluginView: views.Plugin(added.Plugin), SignIn: views.Say(engine.SignInFix(name))}
				return emit(cmd, out, fmt.Sprintf("Added %s, an account of %s.\nSign in with its own credentials: %s\nThen: "+product.Command+" plugins check %s", name, accountOf, out.SignIn, name))
			case dir != "":
				if countSet(cmd, "url", "command", "arg", "env", "auth", "transport", "header", "scope", "description", "permission") > 0 {
					return errors.New("--dir takes everything from the folder's " + plugins.File + "; don't combine it with other flags than --replace")
				}
				added, err = own.AddPluginFolder(cmd.Context(), name, dir, replace, cmd.ErrOrStderr())
			default:
				if c := spec.Command; strings.ContainsAny(c, `/\`) && !filepath.IsAbs(c) {
					return fmt.Errorf("--command %q: use an absolute path (it runs from the daemon, not from here)", c)
				}
				if spec.Env, err = keyValues("--env", env); err != nil {
					return err
				}
				if spec.Headers, err = keyValues("--header", headers); err != nil {
					return err
				}
				var source string
				if source, err = plugins.Source(description, spec, perms); err != nil {
					return err
				}
				added, err = own.AddPlugin(cmd.Context(), name, source, replace, cmd.ErrOrStderr())
			}
			if err != nil {
				return err
			}
			trial := added.Trial
			out := PluginChange{PluginView: views.Plugin(added.Plugin), Trial: &trial}
			if trial.NeedsSignIn {
				out.SignIn = views.Say(engine.SignInFix(name))
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), out)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Added %s (%s %s).\n", name, out.Kind, out.Endpoint)
			if trial.NeedsSignIn {
				fmt.Fprintf(w, "It needs credentials before it can be tried fully.\nSign in: %s\nThen: "+product.Command+" plugins check %s\n", out.SignIn, name)
			} else {
				fmt.Fprintf(w, "Tried it: %s\n", toolSummary(trial.Tools))
				for _, t := range trial.Tools {
					kind := "write"
					if t.Reads() {
						kind = "read-only"
					}
					fmt.Fprintf(w, "  %-32s %s\n", t.Name, kind)
				}
			}
			for _, warn := range trial.Warnings {
				fmt.Fprintf(w, "warning: %s\n", warn)
			}
			return nil
		}),
	}
	f := cmd.Flags()
	f.StringVar(&spec.URL, "url", "", "a remote server's URL")
	f.StringVar(&spec.Command, "command", "", "a local server's command (stdio)")
	f.StringArrayVar(&spec.Args, "arg", nil, "an argument for --command (repeatable)")
	f.StringArrayVar(&env, "env", nil, "KEY=value for --command's environment; values may reference {secret} (repeatable)")
	f.StringVar(&spec.Auth, "auth", "", "remote sign-in: oauth (default), headers or none")
	f.StringVar(&spec.Transport, "transport", "", "remote transport: streamable (default) or sse")
	f.StringArrayVar(&headers, "header", nil, "Name=value sent to a remote server; values may reference {secret} (repeatable)")
	f.StringArrayVar(&spec.Scopes, "scope", nil, "an OAuth scope to request (repeatable)")
	f.StringVar(&dir, "dir", "", "install a plugin folder (an MCP server with a plugin.yaml); it's copied into the app")
	f.StringVar(&description, "description", "", "what the server is for (shown by plugins list)")
	f.StringArrayVar(&perms, "permission", nil, "what the OS must allow the server, e.g. input-monitoring (repeatable; `"+product.Command+" guide plugins` lists them)")
	_ = f.SetAnnotation("env", annRedact, []string{"true"})
	_ = f.SetAnnotation("header", annRedact, []string{"true"})
	f.BoolVar(&replace, "replace", false, "replace a server of the same name")
	f.StringVar(&accountOf, "account-of", "", "add <name> as another account of this plugin, signed in with its own credentials")
	jsonFlag(f, PluginChange{})
	return cmd
}

func keyValues(flag string, kvs []string) (map[string]string, error) {
	if len(kvs) == 0 {
		return nil, nil
	}
	m := map[string]string{}
	for _, kv := range kvs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("%s %q: want name=value", flag, kv)
		}
		m[k] = v
	}
	return m, nil
}

func newPluginsRemoveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a plugin (an MCP server), and forget its credentials",
		Long: "Deletes its folder, plugins/<name>, and forgets its stored credentials. " +
			"An account is removed with its own credentials; the plugin it's an account of, and its, stay.",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			was, err := client.PluginViews(args[0])
			if err != nil {
				return err
			}
			done, err := client.Delete(engine.Plugins, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, PluginChange{PluginView: views.Plugins(was)[0]}, views.Say(done.Text))
		}),
	}
	jsonFlag(cmd.Flags(), PluginChange{})
	return cmd
}

func newPluginsTrustCmd() *cobra.Command {
	var yes, check bool
	cmd := &cobra.Command{
		Use:   "trust <name>",
		Short: "Review what a plugin runs or connects to, and trust it to",
		Long: "Shows the command it runs or the address it's at, the files of its folder that run (their checksums), the secrets it's " +
			"given, and what changed since you last trusted it, then asks. A plugin whose folder was put there, or edited, by hand " +
			"isn't trusted, and nothing of it runs until it is, its check included; another " + plugins.File + ", or another version of a file it runs, " +
			"takes the trust away. `plugins add` trusts what it adds.",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			name := args[0]
			r, err := client.ReviewTrust(engine.Plugins, name)
			if err != nil {
				return err
			}
			view := func() (any, error) {
				v, err := client.PluginViews(name)
				if err != nil || len(v) == 0 {
					return nil, err
				}
				return views.Plugin(v[0]), nil
			}
			return trustFlow(cmd, client, engine.Plugins, name, r, trusting{yes: yes, check: check, what: " to run", view: view, describe: func() error {
				v, err := view()
				if out, ok := v.(views.PluginView); ok && !wantsJSON(cmd) {
					describePlugin(cmd.OutOrStdout(), out)
					describePermissions(cmd.OutOrStdout(), out.Dependencies)
				}
				return err
			}})
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing it)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it runs and what changed; trust nothing")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	jsonFlag(cmd.Flags(), views.PluginView{})
	return cmd
}

func describePlugin(w io.Writer, out views.PluginView) {
	fmt.Fprintf(w, "Trusting the plugin %s lets it use:\n", out.Name)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, f := range out.Reach {
		fmt.Fprintf(tw, "  %s\t%s\n", strings.ToLower(f.Label), strings.ReplaceAll(f.Text, "\n", "\n  \t"))
	}
	fmt.Fprintf(tw, "  as\t%s\n", out.Path)
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "Since you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}

func countSet(cmd *cobra.Command, names ...string) int {
	n := 0
	for _, name := range names {
		if cmd.Flags().Changed(name) {
			n++
		}
	}
	return n
}

func newPluginsCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check [<name>]",
		Short: "Try plugins: the daemon reads each one's tools now and checks them, reporting what " + edge.Nouns + " would get",
		Long: "Asks the daemon to read each plugin's (or one's) tools now, the way it does every few minutes, " +
			"opening the apps a plugin needs, and reports them with what's wrong with them. " +
			"Plugins that run a file of their own folder must declare annotations on every tool. Fails if any plugin " +
			"doesn't start, isn't signed in, or has broken tools.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			checked, err := client.CheckPlugins(cmd.Context(), args...)
			if err != nil {
				return err
			}
			if len(checked) < len(args) {
				checked = []engine.PluginChecked{{Name: args[0], Problem: said.T("no such plugin")}}
			}
			var rows []views.PluginCheck
			for _, c := range checked {
				rows = append(rows, views.PluginChecked(c))
			}
			return reportChecks(cmd, rows, "plugins", func(r views.PluginCheck) (bool, string) {
				line := fmt.Sprintf("FAIL  %s: %s", r.Name, r.Problem)
				if r.OK {
					line = fmt.Sprintf("ok    %s (%s)", r.Name, toolSummary(r.Tools))
				}
				for _, w := range r.Warnings {
					line += "\n      warning: " + w
				}
				return r.OK, line
			})
		}),
	}
	jsonFlag(cmd.Flags(), []views.PluginCheck{})
	return cmd
}

func toolSummary(tools []mcp.Tool) string {
	ro := 0
	for _, t := range tools {
		if t.Reads() {
			ro++
		}
	}
	return fmt.Sprintf("%d tools: %d read-only, %d write", len(tools), ro, len(tools)-ro)
}
