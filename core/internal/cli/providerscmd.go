package cli

import (
	"cmp"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func newProvidersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "providers",
		Short: "What prompts can run on here: Claude Code, Codex and model APIs, side by side",
		Long: "What prompts can run on here, side by side. Each is a file of its own, providers/<name>.yaml in the data folder (`" + product.Command + " paths`). " +
			"One named claude-code or codex is Claude Code or Codex, and holds only a description and Claude Code's usage-limit; any other is a model API:\n\n" +
			"  url: " + api.OllamaURL + "   # its API\n" +
			"  model: qwen3:8b\n" +
			"  description: The computer under the desk\n\n" +
			"Only url is needed; `settings list` says what else goes in one, as " + settings.OfProvider("<name>", "<field>") + ", and `settings set` changes it. " +
			"A file put there is a provider added, an edit is taken in, and a file deleted is a provider removed. One that's disabled keeps its file, and nothing can run on it. " +
			"Each has a key of its own (`auth login <name>`), a model API's kept for the server its url names: change the url, and it needs its key again.",
	}
	cmd.AddCommand(newProvidersAddCmd(), newProvidersRemoveCmd(), newProvidersEnableCmd(true), newProvidersEnableCmd(false), newProvidersListCmd(), newProvidersCheckCmd(), newProvidersOffersCmd(), newProvidersTryCmd(), newProvidersInstallCmd())
	return cmd
}

func newProvidersAddCmd() *cobra.Command {
	var replace bool
	var called, model, app, keepAlive, limit, windowBudget, weeklyBudget, window string
	var context int
	add := &cobra.Command{
		Use:   "add <provider> [<url>]",
		Short: "Add a provider: claude-code, codex, or any other name with the URL of its model API (Anthropic's, or any OpenAI-compatible one)",
		Long: "Writes its file, providers/<name>.yaml (`" + product.Command + " providers --help` says what goes in one), and checks it. Each prompt that lists it can run on it, and does while none before it on the list is set up and enabled: `" +
			product.Command + " settings set " + automations.Key("<name>", settings.LLMProvidersField) + " <providers>` changes a list. " +
			"Given only a URL, it's named after its server, or as --name says.",
		Example: "  " + product.Command + " providers add ollama " + api.OllamaURL + " --model qwen3:8b\n" +
			"  " + product.Command + " providers add anthropic " + api.AnthropicURL + "\n" +
			"  " + product.Command + " providers add claude-code",
		Args: cobra.RangeArgs(1, 2),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			fields, name := map[string]string{}, args[0]
			if len(args) > 1 {
				fields[api.URLField] = args[1]
			} else if strings.Contains(name, "://") {
				fields[api.URLField], name = name, ""
			}
			given := map[string]string{api.ModelField: model, api.AppField: app, api.KeepAliveField: keepAlive, api.ContextField: strconv.Itoa(context),
				usage.LimitField: limit, usage.WindowBudgetField: windowBudget, usage.WeeklyBudgetField: weeklyBudget, usage.WindowField: window}
			for field, value := range given {
				if cmd.Flags().Changed(field) {
					fields[field] = value
				}
			}
			added, err := client.AddProvider(cmp.Or(called, name), fields, replace)
			if err != nil {
				return err
			}
			rows, err := client.CheckProviders(cmd.Context(), added.Name)
			if err != nil {
				return err
			}
			shown := views.Provider(rows[0], time.Now())
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), shown)
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Added %s (%s).\n", added.Name, added.Path)
			for _, p := range shown.Problems {
				fmt.Fprintf(w, "%s\n  fix: %s\n", p.Text, p.Fix)
			}
			return nil
		}),
	}
	add.Flags().StringVar(&called, "name", "", "what to call it")
	add.Flags().StringVar(&model, api.ModelField, "", "the model prompts run on with it when their list gives none")
	add.Flags().StringVar(&app, api.AppField, "", "the app that serves it on this machine, kept open while the provider is enabled")
	add.Flags().StringVar(&keepAlive, api.KeepAliveField, "", "how long its server keeps the model loaded after a request (default 1m)")
	add.Flags().IntVar(&context, api.ContextField, 0, "how many tokens the model holds, prompt and answer together (0: not known)")
	add.Flags().StringVar(&limit, usage.LimitField, "", "Claude Code: past this share of the plan, scheduled runs don't start (default 90)")
	add.Flags().StringVar(&windowBudget, usage.WindowBudgetField, "", "Anthropic's API: what runs may spend in its short budget window, in USD (default 2; 0: no limit)")
	add.Flags().StringVar(&weeklyBudget, usage.WeeklyBudgetField, "", "Anthropic's API: what runs may spend in 7 days, in USD (default 20; 0: no limit)")
	add.Flags().StringVar(&window, usage.WindowField, "", "Anthropic's API: how long its short budget window is (default 5h)")
	add.Flags().BoolVar(&replace, "replace", false, "replace the provider of that name")
	jsonFlag(add.Flags(), views.ProviderView{})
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
			if err := client.EnableProvider(args[0], on); err != nil {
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
	var watch bool
	list := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List the providers: how each does, what runs on it, how much of it is used, and its settings",
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			if watch {
				ctx, say := eachOnALine(cmd.Context(), cmd.OutOrStdout())
				client.WatchProviders(ctx, sayOrWhyNot(say, func(is engine.AsOf[[]engine.Provider]) []views.ProviderView { return views.Providers(is.Is, is.Day) }))
				return nil
			}
			rows, err := client.Providers()
			if err != nil {
				return err
			}
			return emitProviders(cmd, rows)
		}),
	}
	watchFlag(list, &watch)
	jsonFlag(list.Flags(), []views.ProviderView{})
	return list
}

func newProvidersCheckCmd() *cobra.Command {
	check := &cobra.Command{
		Use:         "check [<name>]",
		Annotations: readOnly(),
		Short:       "Check every enabled provider (or the one named) now: its sign-in or key, whether its server answers, its models and its usage",
		Args:        cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			rows, err := client.CheckProviders(cmd.Context(), strings.Join(args, ""))
			if err != nil {
				return err
			}
			return emitProviders(cmd, rows)
		}),
	}
	jsonFlag(check.Flags(), []views.ProviderView{})
	return check
}

func newProvidersOffersCmd() *cobra.Command {
	offers := &cobra.Command{
		Use:         "offers",
		Annotations: readOnly(),
		Short:       "What can be added as a provider on this computer: what was found of each, and the command that adds it",
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			found, err := client.ProviderOffers(cmd.Context())
			if err != nil {
				return err
			}
			offers := views.ProviderOffers(found)
			var text []string
			for _, o := range offers {
				text = append(text, strings.TrimRight(fmt.Sprintf("%-20s %-28s %s", o.Title, o.State, o.About), " "))
				if o.CanAdd && len(o.Add) > 0 {
					text = append(text, "  add it: "+product.Command+" "+strings.Join(o.Add, " "))
				}
			}
			return emit(cmd, offers, strings.Join(text, "\n"))
		}),
	}
	jsonFlag(offers.Flags(), []views.ProviderOfferView{})
	return offers
}

func newProvidersTryCmd() *cobra.Command {
	var name string
	try := &cobra.Command{
		Use:         "try <url>",
		Annotations: readOnly(),
		Short:       "Look at a model API before adding it: whether it answers, whether it wants a key, its models, and a name for it",
		Long:        "Asks the server at the URL which models it has. No key is sent, whatever is stored here. Nothing is added.",
		Args:        cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			found, err := client.TryServer(cmd.Context(), args[0], name)
			if err != nil {
				return err
			}
			v := views.ServerTried(found)
			text := v.Text
			if len(v.Models) > 0 {
				text += "\n  " + strings.Join(v.Models, "\n  ")
			}
			switch {
			case v.NameProblem != "":
				text += "\n" + words.Capitalize(v.NameProblem) + "."
			case v.Answers:
				text += fmt.Sprintf("\nAdd it: %s providers add %s %s", product.Command, v.Name, v.URL)
			}
			return emit(cmd, v, text)
		}),
	}
	try.Flags().StringVar(&name, "name", "", "the name to add it under: says whether it can have it")
	jsonFlag(try.Flags(), views.ServerTriedView{})
	return try
}

func emitProviders(cmd *cobra.Command, rows []engine.Provider) error {
	shown := views.Providers(rows, time.Now())
	if wantsJSON(cmd) {
		return writeJSON(cmd.OutOrStdout(), shown)
	}
	printProviders(cmd.OutOrStdout(), shown)
	return nil
}

func printProviders(w io.Writer, rows []views.ProviderView) {
	if len(rows) == 0 {
		fmt.Fprintf(w, "No providers: `%s providers offers` says what can be added.\n", product.Command)
		return
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%-16s %-16s %s\n", r.Name, r.HealthText, r.Subtitle)
		if r.Description != "" {
			fmt.Fprintf(w, "  %s\n", r.Description)
		}
		if r.Usage != nil && r.Usage.Percent != nil {
			fmt.Fprintf(w, "  Used: %s\n", r.Usage.Text)
		}
		for _, p := range r.Problems {
			fmt.Fprintf(w, "  %s\n", p.Text)
			if p.Fix != "" {
				fmt.Fprintf(w, "    fix: %s\n", p.Fix)
			}
		}
	}
}
