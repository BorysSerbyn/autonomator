package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// PluginInfo is one row of `plugins list --json`.
type PluginInfo struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"` // in-process, remote, local
	Description string `json:"description,omitempty"`
	Endpoint    string `json:"endpoint,omitempty"` // URL or command, for external plugins
	// Permissions are what the OS must allow it before its tools can work,
	// as it declares them (routines that use it need them too).
	Permissions []string `json:"permissions,omitempty"`
	// AccountOf is, for an account (a second sign-in of a plugin under a
	// name of its own), the plugin it's an account of.
	AccountOf string `json:"accountOf,omitempty"`
	// App is the desktop app it needs running, if any.
	App *PluginApp `json:"app,omitempty"`
	// Apps are the further apps it needs (pluginapi.Plugin.Apps).
	Apps []PluginApp `json:"apps,omitempty"`
}

// PluginApp is a desktop app a plugin needs running, and whether it is.
type PluginApp struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
	// Tools, when set, are the only tools that need it.
	Tools []string `json:"tools,omitempty"`
}

// OpenAppOutput is `plugins open-app --json`.
type OpenAppOutput struct {
	Plugin string `json:"plugin"`
	App    string `json:"app"`
	// Running is true: it was running, or opened (else the command fails).
	Running bool `json:"running"`
}

func newPluginsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "plugins", Short: "Plugins (MCP servers) routines can use"}
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List installed plugins: the built-in ones plus servers added in config",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			var rows []PluginInfo
			seen := map[string]bool{}
			for _, p := range a.Plugins.List {
				seen[p.Name] = true
				row := PluginInfo{Name: p.Name, Description: p.Description, Kind: "in-process", Permissions: a.ServerPermissions(p.Name), AccountOf: a.Plugins.Accounts[p.Name]}
				if p.External != nil {
					row.Kind, row.Endpoint = endpoint(a.Config.MCPServers[p.Name])
				}
				if p.App != nil {
					row.App = &PluginApp{Name: p.App.Name, Running: plugins.AppRunning(*p.App), Tools: p.App.Tools}
				}
				for _, app := range p.Apps {
					row.Apps = append(row.Apps, PluginApp{Name: app.Name, Running: plugins.AppRunning(app), Tools: app.Tools})
				}
				rows = append(rows, row)
			}
			for name := range a.Config.MCPServers {
				if !seen[name] {
					kind, ep := endpoint(a.Config.MCPServers[name])
					desc := a.Config.MCPServers[name].Description
					if desc == "" {
						desc = "(from config)"
					}
					rows = append(rows, PluginInfo{Name: name, Kind: kind, Endpoint: ep, Description: desc, Permissions: a.ServerPermissions(name), AccountOf: a.Plugins.Accounts[name]})
				}
			}
			sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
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
				fmt.Fprintf(tw, "%s\t%s\t%s\n", r.Name, r.Kind, desc)
			}
			return tw.Flush()
		}),
	}
	jsonFlag(list.Flags(), []PluginInfo{})
	cmd.AddCommand(list, newPluginsAddCmd(), newPluginsRemoveCmd(), newPluginsCheckCmd(), newPluginsOpenAppCmd())
	return cmd
}

// PluginChange is the output of `plugins add/remove --json`.
type PluginChange struct {
	Plugin string `json:"plugin"`
	// Kind and Endpoint describe the server after the change (absent when removed).
	Kind     string `json:"kind,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	// SignIn is the command that signs in to it, when it needs credentials.
	SignIn string `json:"signIn,omitempty"`
	// AccountOf is, for an account added or removed, the plugin it's an
	// account of.
	AccountOf string `json:"accountOf,omitempty"`
	// Trial is what trying it found (adds only).
	Trial *PluginTrial `json:"trial,omitempty"`
}

func newPluginsAddCmd() *cobra.Command {
	var spec pluginapi.ServerSpec
	var env, headers, perms []string
	var dir, accountOf string
	var replace bool
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Add an MCP server routines can use, after trying it (this starts the server)",
		Long: "Adds a remote (--url) or local (--command) MCP server under <name>, or installs a plugin folder " +
			"(--dir: an MCP server with a plugin.yaml giving its command, args, env and description; the folder is " +
			"copied into the app). First it tries the server: starts it, does the MCP handshake and checks its " +
			"tools; if that fails nothing is added. This runs the server's code. A plugin folder's tools must all " +
			"declare annotations (readOnlyHint). A server that needs credentials is tried as far as it can be; " +
			"sign in with `auth login <name>`, then `plugins check <name>`. Secrets are referenced as {key} in " +
			"--header/--env values (or the manifest's env), never given here. Routines use it by listing <name> " +
			"in autonomator.servers. With --account-of <plugin>, <name> is instead another account of that plugin (a " +
			"built-in one or an added server): the same server under its own name, with credentials of its own " +
			"(`auth login <name>`). How to add one, or write your own: `" + product.Command + " guide plugins`.",
		Example: "  " + product.Command + " plugins add notion --url https://mcp.notion.com/mcp\n" +
			"  " + product.Command + " plugins add weather --dir ./weather-mcp\n" +
			"  " + product.Command + " plugins add acme --url https://mcp.acme.dev --auth headers --header 'Authorization=Bearer {acme-key}'\n" +
			"  " + product.Command + " plugins add files --command npx --arg -y --arg @modelcontextprotocol/server-filesystem --arg ~/notes\n" +
			"  " + product.Command + " plugins add notion-work --account-of notion",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			var err error
			name := args[0]
			if accountOf != "" {
				if countSet(cmd, "url", "command", "arg", "env", "auth", "transport", "header", "scope", "dir", "description", "permission", "replace") > 0 {
					return errors.New("--account-of takes everything from the plugin it's an account of; don't combine it with other flags")
				}
				if err := a.Plugins.AddAccount(a.Layout.Config(), name, accountOf); err != nil {
					return err
				}
				out := PluginChange{Plugin: name, AccountOf: accountOf, SignIn: product.Command + " auth login " + name}
				return emit(cmd, out, fmt.Sprintf("Added %s, an account of %s.\nSign in with its own credentials: %s\nThen: "+product.Command+" plugins check %s", name, accountOf, out.SignIn, name))
			}
			if of, ok := a.Plugins.AccountOf(name); ok {
				return fmt.Errorf("%q is an account of %s; choose another name", name, of)
			}
			if !config.ValidName(name) {
				return fmt.Errorf("%q can't name a plugin: lowercase letters, digits and dashes", name)
			}
			if _, ok := a.Plugins.InProcess(name); ok {
				return fmt.Errorf("%q is a built-in plugin; choose another name", name)
			}
			prev, exists := a.Config.MCPServers[name]
			if exists && !replace {
				return fmt.Errorf("%q already exists; use --replace to replace it", name)
			}
			if c := spec.Command; c != "" && strings.ContainsAny(c, plugins.PathSeparators) && !filepath.IsAbs(c) {
				return fmt.Errorf("--command %q: use an absolute path (it runs from the scheduler, not from here)", c)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Trying %s: starting it, MCP handshake, listing its tools…\n", name)
			var trial PluginTrial
			finish := func(bool) {}
			server := config.Server{Permissions: perms}
			if server.Permissions, err = permissions.Check("--permission", perms); err != nil {
				return err
			}
			if dir != "" {
				if spec.URL != "" || spec.Command != "" || len(spec.Args)+len(env)+len(headers)+len(perms) > 0 {
					return errors.New("--dir takes everything from the folder's plugin.yaml; don't combine it with --url, --command, --arg, --env, --header or --permission")
				}
				var t plugins.Trial
				if server, t, finish, err = a.Plugins.Install(cmd.Context(), a.Layout.Plugins(), name, dir); err != nil {
					return err
				}
				trial, _ = trialOf(t, nil)
				spec = server.ServerSpec
			} else {
				if spec.Env, err = keyValues("--env", env); err != nil {
					return err
				}
				if spec.Headers, err = keyValues("--header", headers); err != nil {
					return err
				}
				if err := config.ValidateServer(name, spec); err != nil {
					return err
				}
				if trial, err = trialOf(a.Plugins.Try(cmd.Context(), name, &spec, false)); err != nil {
					return fmt.Errorf("trial failed, nothing added: %w", err)
				}
			}
			server.ServerSpec = spec
			if err := config.SetServer(a.Layout.Config(), name, server); err != nil {
				finish(false)
				return err
			}
			finish(true)
			// A replaced plugin folder the new definition no longer uses.
			if exists && plugins.Managed(a.Layout.Plugins(), prev) && filepath.Clean(prev.Dir) != filepath.Clean(spec.Dir) {
				_ = os.RemoveAll(prev.Dir)
			}
			kind, ep := endpoint(spec)
			out := PluginChange{Plugin: name, Kind: kind, Endpoint: ep, Trial: &trial}
			if trial.NeedsSignIn {
				out.SignIn = product.Command + " auth login " + name
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), out)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Added %s (%s %s).\n", name, kind, ep)
			if trial.NeedsSignIn {
				fmt.Fprintf(w, "It needs credentials before it can be tried fully.\nSign in: %s\nThen: "+product.Command+" plugins check %s\n", out.SignIn, name)
			} else {
				fmt.Fprintf(w, "Tried it: %s\n", toolSummary(trial.Tools))
				for _, t := range trial.Tools {
					kind := "write"
					if t.ReadOnly {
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
	f.StringVar(&spec.Description, "description", "", "what the server is for (shown by plugins list)")
	f.StringArrayVar(&perms, "permission", nil, "what the OS must allow the server, e.g. input-monitoring (repeatable; `"+product.Command+" guide plugins` lists them)")
	_ = f.SetAnnotation("env", annRedact, []string{"true"})
	_ = f.SetAnnotation("header", annRedact, []string{"true"})
	f.BoolVar(&replace, "replace", false, "replace a server of the same name (a built-in preset is overridden)")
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
		Short: "Remove an MCP server added in config, and forget its credentials",
		Long: "Removes mcpServers.<name> from config, deletes its folder if it was installed with --dir, and " +
			"forgets its stored credentials. For a built-in preset that " +
			"config overrode, the preset applies again (its credentials are kept). Built-in plugins can't be removed. " +
			"An account is removed with its own credentials; the plugin it's an account of, and its, stay.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			if of, ok := a.Plugins.AccountOf(name); ok {
				if err := a.RemoveAccount(name); err != nil {
					return err
				}
				return emit(cmd, PluginChange{Plugin: name, AccountOf: of}, fmt.Sprintf("Removed %s, an account of %s, and its credentials.", name, of))
			}
			p, bundled := a.Plugins.Find(name)
			if bundled && p.InProcess != nil {
				return fmt.Errorf("%q is a built-in plugin; it can't be removed", name)
			}
			if accts := a.Plugins.AccountsOf(name); len(accts) > 0 && !bundled {
				return fmt.Errorf("%s has accounts (%s): remove them first", name, strings.Join(accts, ", "))
			}
			spec := a.Config.MCPServers[name]
			removed, err := config.RemoveServer(a.Layout.Config(), name)
			if err != nil {
				return err
			}
			// Only once it's out of config: credentials and its folder.
			if removed && !bundled {
				if err := logout(a, name); err != nil {
					return fmt.Errorf("removed %s, but couldn't forget its credentials: %w", name, err)
				}
			}
			if removed && plugins.Managed(a.Layout.Plugins(), spec) {
				if err := os.RemoveAll(spec.Dir); err != nil {
					return fmt.Errorf("removed %s, but not its folder: %w", name, err)
				}
			}
			if !removed {
				if bundled {
					return fmt.Errorf("%q is a built-in preset, not added in config; it can't be removed", name)
				}
				return fmt.Errorf("no plugin %q in config", name)
			}
			out := PluginChange{Plugin: name}
			msg := fmt.Sprintf("Removed %s.", name)
			if bundled && p.External != nil {
				out.Kind, out.Endpoint = endpoint(*p.External)
				msg = fmt.Sprintf("Removed the config override of %s; the built-in preset applies again.", name)
			}
			return emit(cmd, out, msg)
		}),
	}
	jsonFlag(cmd.Flags(), PluginChange{})
	return cmd
}

// endpoint is a server's kind (remote or local) and where it is (its URL
// or command).
func endpoint(s pluginapi.ServerSpec) (kind, where string) {
	if config.Remote(s) {
		return "remote", s.URL
	}
	return "local", s.Command
}

// countSet is how many of the named flags are set.
func countSet(cmd *cobra.Command, names ...string) int {
	n := 0
	for _, name := range names {
		if cmd.Flags().Changed(name) {
			n++
		}
	}
	return n
}

func newPluginsOpenAppCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "open-app <plugin|app>",
		Short: "Open the desktop app a plugin needs running (iMCP, say), in the background, unless it's running",
		Long: "Some plugins need an app running (pluginapi.Plugin.App): setup has a step while it isn't. The scheduler " +
			"keeps it open while routines or hooks that are on use the plugin (plugins.open-apps), and a run opens it " +
			"before connecting; this opens it now. Given a plugin, it opens its first app; given an app's name (a plugin's " +
			"further app, pluginapi.Plugin.Apps), that app.",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			app, plugin, ok := a.Plugins.FindApp(args[0])
			if !ok {
				return fmt.Errorf("%s needs no app running (or isn't a plugin: `%s plugins list`)", args[0], product.Command)
			}
			if err := plugins.OpenApp(cmd.Context(), app); err != nil {
				return err
			}
			return emit(cmd, OpenAppOutput{Plugin: plugin, App: app.Name, Running: true}, app.Name+" is running.")
		}),
	}
	jsonFlag(cmd.Flags(), OpenAppOutput{})
	return cmd
}

// PluginTool is one of a plugin's tools, as a routine would see it.
type PluginTool struct {
	Name string `json:"name"`
	// ReadOnly tools run in dry runs; the others are writes (intercepted).
	ReadOnly bool `json:"readOnly"`
	// Annotated is whether the tool declares annotations (readOnlyHint) at all.
	Annotated bool `json:"annotated"`
}

// PluginTrial is what trying a plugin found.
type PluginTrial struct {
	Tools []PluginTool `json:"tools,omitempty"`
	// NeedsSignIn means it couldn't be tried further without credentials
	// (`auth login <name>`, then `plugins check <name>`).
	NeedsSignIn bool     `json:"needsSignIn,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

// trialOf is a plugin's trial (plugins.Set.Try) as the commands' output says it.
func trialOf(t plugins.Trial, err error) (PluginTrial, error) {
	out := PluginTrial{NeedsSignIn: t.NeedsSignIn, Warnings: t.Warnings}
	for _, x := range t.Tools {
		out.Tools = append(out.Tools, PluginTool(x))
	}
	return out, err
}

// PluginCheck is one row of `plugins check --json`.
type PluginCheck struct {
	Plugin string `json:"plugin"`
	OK     bool   `json:"ok"`
	// Problem is why routines couldn't use it (doesn't start, not signed in, bad tools).
	Problem string `json:"problem,omitempty"`
	PluginTrial
}

func newPluginsCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check [<name>]",
		Short: "Try plugins: start each server, check its tools, report what routines would get",
		Long: "Connects to each plugin (or one) the way a routine would, lists its tools and checks them. " +
			"Plugins installed from a folder must declare annotations on every tool. Fails if any plugin " +
			"doesn't start, isn't signed in, or has broken tools.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			var err error
			var names []string
			if len(args) == 1 {
				names = args
			} else {
				for _, p := range a.Plugins.List {
					if p.InProcess != nil {
						names = append(names, p.Name)
					}
				}
				for n := range a.Config.MCPServers {
					names = append(names, n)
				}
				sort.Strings(names)
			}
			var rows []PluginCheck
			for _, name := range names {
				p, found := a.Plugins.Find(name)
				inProcess := found && p.InProcess != nil
				spec, configured := a.Config.MCPServers[name]
				row := PluginCheck{Plugin: name}
				switch {
				case !configured && !inProcess:
					row.Problem = "no such plugin"
				default:
					row.PluginTrial, err = trialOf(a.Plugins.Try(cmd.Context(), name, nil, configured && plugins.Managed(a.Layout.Plugins(), spec)))
					switch {
					case err != nil:
						row.Problem = err.Error()
					case row.NeedsSignIn:
						row.Problem = "not signed in: " + product.Command + " auth login " + name
					}
				}
				row.OK = row.Problem == ""
				rows = append(rows, row)
			}
			return reportChecks(cmd, rows, "plugins", func(r PluginCheck) (bool, string) {
				line := fmt.Sprintf("FAIL  %s: %s", r.Plugin, r.Problem)
				if r.OK {
					line = fmt.Sprintf("ok    %s (%s)", r.Plugin, toolSummary(r.Tools))
				}
				for _, w := range r.Warnings {
					line += "\n      warning: " + w
				}
				return r.OK, line
			})
		}),
	}
	jsonFlag(cmd.Flags(), []PluginCheck{})
	return cmd
}

// toolSummary is "3 tools: 2 read-only, 1 write".
func toolSummary(tools []PluginTool) string {
	ro := 0
	for _, t := range tools {
		if t.ReadOnly {
			ro++
		}
	}
	return fmt.Sprintf("%d tools: %d read-only, %d write", len(tools), ro, len(tools)-ro)
}
