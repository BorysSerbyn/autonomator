package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func newSetupCmd() *cobra.Command {
	var providerOnly, watch bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Guided setup: what only I can set up, such as a provider to run prompts on, sign-ins, permissions and trusting " + edge.Nouns,
		Long: "In a terminal, asks for a provider to run prompts on, unless there is one, then goes through each setup problem and asks before fixing " +
			"it. With --json it changes nothing: it lists the setup problems, each with its fix and the commands that " +
			"take it, for an LLM or a frontend guiding me. Run it again any time.",
		Args: cobra.NoArgs,
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, _ []string) error {
			if watch {
				ctx, say := eachOnALine(cmd.Context(), cmd.OutOrStdout())
				own.WatchSetup(ctx, sayOrWhyNot(say, views.Setup))
				return nil
			}
			if wantsJSON(cmd) {
				ps, err := own.Setup()
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), views.Setup(ps))
			}
			if !isTerminal(os.Stdin) {
				return errors.New("setup asks questions: run it in a terminal, or see what's left with --json")
			}
			return setupInteractive(cmd, own, providerOnly)
		}),
	}
	watchFlag(cmd, &watch)
	jsonFlag(cmd.Flags(), views.SetupOutput{}).Usage = "list the setup problems and the commands that fix each, changing nothing"
	cmd.Flags().BoolVar(&providerOnly, "provider", false, "only add a provider, even when there is one (the installer runs it)")
	return cmd
}

func setupInteractive(cmd *cobra.Command, client *engine.CommandsOwn, providerOnly bool) error {
	w := cmd.OutOrStdout()
	p := newPrompt(cmd)
	self := func(args ...string) { runSelf(cmd, args...) }
	if _, err := client.Setup(); err != nil {
		return err
	}
	fmt.Fprintln(w, "Providers")
	if err := setupProviders(cmd, client, p, self, providerOnly); err != nil || providerOnly {
		return err
	}
	ps, err := client.Setup()
	if err != nil {
		return err
	}
	for _, sp := range views.Setup(ps).Problems {
		fixProblem(cmd, p, self, sp)
	}
	if ps, err = client.Setup(); err != nil {
		return err
	}
	if len(ps) == 0 {
		fmt.Fprintln(w, "\nAll set. `"+product.Command+" "+edge.Tree+" list` shows your "+edge.Tree+"; `"+product.Command+" status` explains a red light.")
		return nil
	}
	fmt.Fprintln(w, "\nStill to do (run `"+product.Command+" setup` again any time):")
	for _, sp := range views.Setup(ps).Problems {
		fmt.Fprintln(w, "  - "+words.Capitalize(sp.Text))
	}
	return nil
}

func fixProblem(cmd *cobra.Command, p *prompt, self func(...string), sp views.SetupProblem) {
	fmt.Fprintln(cmd.OutOrStdout(), "\n"+words.Capitalize(sp.Text))
	for _, a := range sp.Actions {
		switch {
		case a.Setting != "":
		case a.Name == "add" || a.Name == "check":
			fmt.Fprintln(cmd.OutOrStdout(), "  "+words.Capitalize(sp.Fix))
			return
		case a.Review:
			self(slices.DeleteFunc(slices.Clone(a.Command), func(arg string) bool { return arg == "--yes" })...)
			return
		case p.Confirm("  "+words.Capitalize(sp.Fix)+". Now?", true):
			self(a.Command...)
			return
		default:
			return
		}
	}
	if sp.Fix != "" && len(sp.Actions) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "  "+words.Capitalize(sp.Fix))
	}
}

func setupProviders(cmd *cobra.Command, client *engine.CommandsOwn, p *prompt, self func(...string), askAgain bool) error {
	w := cmd.OutOrStdout()
	there, err := client.Providers()
	if err != nil {
		return err
	}
	var enabled []string
	for _, is := range there {
		if is.Enabled {
			enabled = append(enabled, is.Name)
		}
	}
	now := "none"
	if len(enabled) > 0 {
		now = strings.Join(enabled, ", ")
	}
	fmt.Fprintln(w, "  Now: "+now)
	need, err := client.GetSetting(settings.NeedsProvider)
	if err != nil || !askAgain && (len(enabled) > 0 || !need.IsDefault) {
		return err
	}
	name, err := chooseProvider(cmd, client, p, there, len(enabled) == 0)
	if err != nil || name == "" {
		return err
	}
	if there, err = client.Providers(); err != nil {
		return err
	}
	if i := slices.IndexFunc(there, func(is engine.Provider) bool { return is.Name == name }); i >= 0 {
		if err := setupProvider(cmd, client, p, there[i], self); err != nil {
			return err
		}
	}
	checked, err := client.CheckProviders(cmd.Context(), name)
	if err != nil {
		return err
	}
	for _, is := range views.Providers(checked, time.Now()) {
		for _, problem := range is.Problems {
			fixProblem(cmd, p, self, problem)
		}
	}
	return nil
}

func chooseProvider(cmd *cobra.Command, own *engine.CommandsOwn, p *prompt, there []engine.Provider, none bool) (name string, err error) {
	found, err := own.ProviderOffers(cmd.Context())
	if err != nil {
		return "", err
	}
	offers := slices.DeleteFunc(views.ProviderOffers(found), func(o views.ProviderOfferView) bool { return !o.CanAdd })
	picks := settings.Setting{EnumHelp: map[string]string{}}
	add := func(name, help string) { picks.Enum, picks.EnumHelp[name] = append(picks.Enum, name), help }
	for _, is := range there {
		help := "Added: " + is.Title
		if !is.Enabled {
			help += " (disabled)"
		}
		add(is.Name, help)
	}
	for i, o := range offers {
		if o.AsksURL {
			offers[i].Name = settings.ModelAPI
			add(settings.ModelAPI, o.Title+": "+words.Uncapitalize(o.About))
			continue
		}
		add(o.Name, o.Title+": "+words.Uncapitalize(o.State))
	}
	if none {
		add(noProvider, "No model: only programs and streams run")
	}
	fmt.Fprintln(p.out, "  Which provider should your "+edge.Nouns+" be able to run on? Each runs on the first on its own list that's set up; run this again to add another.")
	for i, line := range engine.ChoiceLines(picks, "", "  ") {
		fmt.Fprintf(p.out, "    %d. %s\n", i+1, line)
	}
	for {
		answer := strings.ToLower(p.Pick("  Number or name [Enter: choose later]:", picks.Enum))
		i := slices.IndexFunc(offers, func(o views.ProviderOfferView) bool { return o.Name == answer })
		switch {
		case answer == "":
			return "", nil
		case !slices.Contains(picks.Enum, answer):
			fmt.Fprintf(p.out, "  %q isn't one of them: a number from 1 to %d, or a name\n", answer, len(picks.Enum))
		case answer == noProvider:
			return "", needNoProvider(cmd, own.Client)
		case i < 0:
			return answer, nil
		case offers[i].AsksURL:
			return addServer(cmd.Context(), own.Client, p)
		case len(offers[i].Steps) == 0:
			return answer, addsAt(own.Client, answer, offers[i].URL)
		default:
			at := slices.IndexFunc(found, func(o engine.ProviderOffer) bool { return o.Name == answer })
			known, _ := api.ServedBy(found[at].App)
			if name, added := installsOffer(cmd, own, p, known); added {
				return name, nil
			}
		}
	}
}

func addsAt(client *engine.Client, name, url string) error {
	fields := map[string]string{}
	if url != "" {
		fields[api.URLField] = url
	}
	_, err := client.AddProvider(name, fields, false)
	return err
}

func installsOffer(cmd *cobra.Command, own *engine.CommandsOwn, p *prompt, known api.KnownAPI) (name string, added bool) {
	fmt.Fprintln(p.out, "  "+known.About)
	for i, step := range views.InstallSteps(known) {
		fmt.Fprintf(p.out, "    %d. %s\n", i+1, strings.TrimSuffix(step.Title+". "+step.Detail, ". "))
	}
	for _, script := range known.Scripts() {
		fmt.Fprintf(p.out, "\n  %s:\n    %s\n", script, strings.ReplaceAll(strings.TrimSpace(known.Script(script)), "\n", "\n    "))
	}
	if !p.Confirm("  Go ahead?", true) {
		return "", false
	}
	was := ""
	is := installsProvider(cmd.Context(), own, known, terminal{cmd.InOrStdin(), p.out, cmd.ErrOrStderr()}, func(is views.ProviderInstall) {
		if !is.Done && is.Text != was {
			fmt.Fprintln(p.out, "  "+is.Text)
			was = is.Text
		}
	})
	for _, step := range is.Steps {
		if step.Fix != "" {
			fmt.Fprintln(p.out, "  "+step.Fix)
		}
	}
	return is.Name, is.Done
}

const noProvider = "none"

func needNoProvider(cmd *cobra.Command, client *engine.Client) error {
	if _, err := client.SetSetting(settings.NeedsProvider, "false"); err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), "  Only programs and streams run then, until there's a provider (`"+product.Command+" setup --provider`).")
	return nil
}

func addServer(ctx context.Context, client *engine.Client, p *prompt) (added string, err error) {
	for {
		url := p.Ask("  The URL of an OpenAI-compatible one, or Anthropic's [Enter: none]:")
		if url == "" {
			return "", nil
		}
		is, err := client.TryServer(ctx, url, "")
		if err != nil {
			fmt.Fprintf(p.out, "  %s, e.g. %s\n", words.Capitalize(views.Worded(err).Error()), api.OllamaURL)
			continue
		}
		fmt.Fprintln(p.out, "  "+views.ServerTried(is).Text)
		if len(is.Added) > 0 {
			return is.Added[0], nil
		}
		return addNamed(client, p, is)
	}
}

func addNamed(client *engine.Client, p *prompt, is engine.ServerTried) (string, error) {
	for {
		answer := strings.ToLower(p.Ask("  What should it be called here? [Enter: " + is.Name + "]:"))
		name := cmp.Or(answer, is.Name)
		err := addsAt(client, name, is.URL)
		if err == nil || answer == "" {
			return name, err
		}
		fmt.Fprintln(p.out, "  "+words.Capitalize(views.Worded(err).Error()))
	}
}

func setupProvider(cmd *cobra.Command, client *engine.CommandsOwn, p *prompt, is engine.Provider, self func(...string)) error {
	w, ctx := p.out, cmd.Context()
	if !is.Enabled {
		if !p.Confirm("  "+is.Name+" is disabled. Enable it?", true) {
			return nil
		}
		if err := client.EnableProvider(is.Name, true); err != nil {
			return err
		}
	}
	if is.URL == "" || api.Protocol(is.URL) == api.AnthropicProtocol {
		return nil
	}
	served, err := client.ModelsServed(ctx, is.Name)
	if err != nil {
		return err
	}
	q := "  The server at %s needs an API key. Enter it now?"
	if served.KeyRefused {
		q = "  The server at %s refuses its API key. Enter another now?"
	}
	if served.NeedsKey && p.Confirm(fmt.Sprintf(q, is.URL), true) {
		self("auth", "login", is.Name)
		if served, err = client.ModelsServed(ctx, is.Name); err != nil {
			return err
		}
	}
	keep := ""
	if is.Model != "" {
		keep = " [Enter keeps " + is.Model + "]"
	}
	byName := "  Which model should " + edge.Nouns + " run on, when their list gives none? Its name on the server (e.g. qwen3:8b)" + keep + ":"
	var model string
	switch {
	case served.Problem != "":
		fmt.Fprintln(w, "  "+words.Capitalize(served.Problem)+".")
		model = p.Ask(byName)
	case served.Listed && len(served.Models) > 0:
		fmt.Fprintln(w, "  Which model should "+edge.Nouns+" run on, when their list gives none? The server has:")
		for i, id := range served.Names() {
			fmt.Fprintf(w, "    %d. %s\n", i+1, id)
		}
		model = p.Pick("  Number or name"+keep+":", served.Names())
	case served.Listed:
		fmt.Fprintln(w, "  The server has no models yet (on Ollama, pull one in a terminal: `ollama pull qwen3:8b`).")
		model = p.Ask(byName)
	default:
		model = p.Ask(byName)
	}
	if model != "" {
		if _, err := client.SetSetting(settings.OfProvider(is.Name, api.ModelField), model); err != nil {
			return err
		}
	}
	return nil
}

func unpackScripts(from fs.FS, folder string) error {
	return fs.WalkDir(from, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(from, path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(folder, path), b, 0o700)
	})
}

func runSelf(cmd *cobra.Command, args ...string) {
	exe, err := os.Executable()
	config, noConfig := configPath(cmd)
	if err = cmp.Or(err, noConfig); err == nil {
		c := exec.Command(exe, append([]string{"--config", config}, args...)...)
		c.Stdin, c.Stdout, c.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
		err = c.Run()
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		fmt.Fprintln(cmd.ErrOrStderr(), "  ", err)
	}
}
