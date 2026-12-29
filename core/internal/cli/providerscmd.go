package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func newProvidersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "providers",
		Short: "What prompts can run on here: Claude Code, Codex and model APIs, side by side",
		Long: "What prompts can run on here, side by side. Each is a file of its own, providers/<name>.yaml in the data folder (`" + product.Command + " paths`). " +
			"One named claude-code or codex is Claude Code or Codex, and holds only a description; any other is a model API:\n\n" +
			"  url: " + api.OllamaURL + "   # its API\n" +
			"  model: qwen3:8b\n" +
			"  description: The computer under the desk\n\n" +
			"Only url is needed; `settings list` says what else goes in one, as " + api.Setting("<name>", "<field>") + ", and `settings set` changes it. " +
			"A file put there is a provider added, an edit is taken in, and a file deleted is a provider removed. One that's disabled keeps its file, and nothing can run on it. " +
			"Each has a key of its own (`auth login <name>`), a model API's kept for the server its url names: change the url, and it needs its key again.",
	}
	cmd.AddCommand(newProvidersAddCmd(), newProvidersRemoveCmd(), newProvidersEnableCmd(true), newProvidersEnableCmd(false), newProvidersListCmd())
	return cmd
}

func newProvidersAddCmd() *cobra.Command {
	var replace bool
	var model, app, keepAlive string
	var context int
	add := &cobra.Command{
		Use:   "add <name> [<url>]",
		Short: "Add a provider: claude-code, codex, or any other name with the URL of its model API (Anthropic's, or any OpenAI-compatible one)",
		Long: "Writes its file, providers/<name>.yaml (`" + product.Command + " providers --help` says what goes in one). It doesn't change what prompts run on: `" +
			product.Command + " settings set " + settings.BackendSetting + " <name>` does.",
		Example: "  " + product.Command + " providers add ollama " + api.OllamaURL + " --model qwen3:8b\n" +
			"  " + product.Command + " providers add anthropic " + api.AnthropicURL + "\n" +
			"  " + product.Command + " providers add claude-code",
		Args: cobra.RangeArgs(1, 2),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			fields := map[string]string{}
			if len(args) > 1 {
				fields[api.URLField] = args[1]
			}
			for field, value := range map[string]string{api.ModelField: model, api.AppField: app, api.KeepAliveField: keepAlive, api.ContextField: strconv.Itoa(context)} {
				if cmd.Flags().Changed(field) {
					fields[field] = value
				}
			}
			added, err := client.AddProvider(args[0], fields, replace)
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), added)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Added %s (%s).\n", added.Name, added.Path)
			if !added.InUse {
				fmt.Fprintf(w, "Run your prompts on it: %s settings set %s %s\n", product.Command, settings.BackendSetting, added.Name)
			}
			if added.Kind == settings.ModelAPI {
				fmt.Fprintf(w, "Store its key, if it needs one: %s auth login %s\n", product.Command, added.Name)
			}
			return nil
		}),
	}
	add.Flags().StringVar(&model, api.ModelField, "", "the model prompts run on with it (default each prompt's own)")
	add.Flags().StringVar(&app, api.AppField, "", "the app that serves it on this machine, kept open while it's in use")
	add.Flags().StringVar(&keepAlive, api.KeepAliveField, "", "how long its server keeps the model loaded after a request (default 1m)")
	add.Flags().IntVar(&context, api.ContextField, 0, "how many tokens the model holds, prompt and answer together (0: not known)")
	add.Flags().BoolVar(&replace, "replace", false, "replace the provider of that name")
	jsonFlag(add.Flags(), engine.Provider{})
	return add
}

func newProvidersEnableCmd(on bool) *cobra.Command {
	use, short, done := "disable <name>", "Disable a provider: nothing can run on it, and its file and key stay", "Disabled %s.\n"
	if on {
		use, short, done = "enable <name>", "Enable a disabled provider again", "Enabled %s.\n"
	}
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			if _, err := client.SetEnabled(engine.Providers, args[0], on); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), done, args[0])
			return nil
		}),
	}
}

func newProvidersRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a provider and its key",
		Args:  cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			done, err := client.Delete(engine.Providers, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), views.Say(done.Text))
			return nil
		}),
	}
}

func newProvidersListCmd() *cobra.Command {
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List the providers, and which of them prompts run on",
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			rows, err := client.Providers()
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			printProviders(cmd.OutOrStdout(), rows)
			return nil
		}),
	}
	jsonFlag(list.Flags(), []engine.Provider{})
	return list
}

func printProviders(w io.Writer, rows []engine.Provider) {
	if len(rows) == 0 {
		fmt.Fprintf(w, "No providers: `%s setup --backend` adds one.\n", product.Command)
		return
	}
	for _, r := range rows {
		now := ""
		switch {
		case !r.Enabled:
			now = "disabled"
		case r.InUse:
			now = "in use"
		}
		fmt.Fprintln(w, strings.TrimRight(fmt.Sprintf("%-16s %-8s %s  %s", r.Name, now, r.URL, r.Model), " "))
		if r.Description != "" {
			fmt.Fprintf(w, "  %s\n", r.Description)
		}
		for _, p := range r.Problems {
			fmt.Fprintf(w, "  %s\n    fix: %s\n", p.Text, p.Fix)
		}
	}
}
