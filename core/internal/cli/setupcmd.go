package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func newSetupCmd() *cobra.Command {
	var backendOnly bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Guided setup: what only I can set up, such as the model backend, sign-ins, permissions and trusting " + edge.Nouns,
		Long: "In a terminal, asks for the model backend, then goes through each setup problem and asks before fixing " +
			"it. With --json it changes nothing: it lists the setup problems, each with its fix and the commands that " +
			"take it, for an LLM or a frontend guiding me. Run it again any time.",
		Args: cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			if wantsJSON(cmd) {
				ps, err := client.Setup()
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), views.Setup(ps))
			}
			if !isTerminal(os.Stdin) {
				return errors.New("setup asks questions: run it in a terminal, or see what's left with --json")
			}
			return setupInteractive(cmd, client, backendOnly)
		}),
	}
	jsonFlag(cmd.Flags(), views.SetupOutput{}).Usage = "list the setup problems and the commands that fix each, changing nothing"
	cmd.Flags().BoolVar(&backendOnly, "backend", false, "only choose the model backend, even when one is chosen and works (the installer runs it)")
	return cmd
}

func setupInteractive(cmd *cobra.Command, client *engine.Client, backendOnly bool) error {
	w := cmd.OutOrStdout()
	p := newPrompt(cmd)
	self := func(args ...string) { runSelf(cmd, args...) }
	if _, err := client.Setup(); err != nil {
		return err
	}
	fmt.Fprintln(w, "Model backend")
	if err := setupBackend(cmd, client, p, self, backendOnly); err != nil || backendOnly {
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

func setupBackend(cmd *cobra.Command, client *engine.Client, p *prompt, self func(...string), askAgain bool) error {
	w := cmd.OutOrStdout()
	b, err := client.BackendState(cmd.Context())
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "  Now: "+views.Say(b.Status()))
	if b.Chosen && b.Problem.IsZero() && !askAgain {
		return nil
	}
	chosen := b.Chosen
	def, _ := settings.Lookup("llm.backend")
	fmt.Fprintln(w, "  Which backend should run your "+edge.Nouns+"?")
	for i, line := range engine.ChoiceLines(def, "", "  ") {
		fmt.Fprintf(w, "    %d. %s\n", i+1, line)
	}
	enter := "[Enter keeps " + b.Name + "]"
	if !chosen {
		enter = "[Enter: choose later]"
	}
	for {
		choice := strings.ToLower(p.Pick("  Number or name "+enter+":", def.Enum))
		if choice == "" && !chosen {
			return nil
		}
		if choice == "" || choice == b.Name && chosen {
			break
		}
		if !slices.Contains(def.Enum, choice) {
			fmt.Fprintf(w, "  %q isn't one of them: a number from 1 to %d, or a name\n", choice, len(def.Enum))
			continue
		}
		if _, err := client.SetSetting("llm.backend", choice); err != nil {
			return err
		}
		break
	}
	if b, err = client.BackendState(cmd.Context()); err != nil {
		return err
	}
	if b.Name == api.APIBackend {
		if err := setupAPI(cmd, client, p, self); err != nil {
			return err
		}
		if b, err = client.BackendState(cmd.Context()); err != nil {
			return err
		}
	}
	if b.SignIn != "" && p.Confirm("  "+words.Capitalize(views.Say(b.Problem))+". Sign in to "+b.SignIn+" now?", true) {
		self("auth", "login", b.SignIn)
	} else if !b.Problem.IsZero() {
		fmt.Fprintln(w, "  Still needed: "+views.Say(b.Problem))
	}
	return nil
}

func setupAPI(cmd *cobra.Command, client *engine.Client, p *prompt, self func(...string)) error {
	w, ctx := p.out, cmd.Context()
	set, err := client.GetSetting(api.URLSetting)
	if err != nil {
		return err
	}
	url := set.ValueText
	fmt.Fprintln(w, "  Which model API?")
	var names []string
	for i, k := range api.KnownAPIs {
		names = append(names, k.Name)
		fmt.Fprintf(w, "    %d. %s\n", i+1, k.Name)
	}
	var known api.KnownAPI
	for {
		answer := p.Pick("  Number, or the URL of any OpenAI-compatible one [Enter keeps "+url+api.Note(url)+"]:", names)
		if answer == "" {
			break
		}
		if i := slices.Index(names, answer); i >= 0 {
			known = api.KnownAPIs[i]
			answer = known.URL
		}
		if (api.OpenAICompat{BaseURL: answer}).CheckURL() != nil {
			fmt.Fprintf(w, "  %q isn't an http(s) URL, e.g. %s\n", answer, settings.OllamaURL)
			continue
		}
		if _, err := client.SetSetting(api.URLSetting, answer); err != nil {
			return err
		}
		url = answer
		break
	}
	if api.Protocol(url) == api.AnthropicProtocol {
		return nil
	}
	served, err := client.ModelsServed(ctx)
	if err != nil {
		return err
	}
	if served, err = startKnown(cmd, client, p, known, served); err != nil {
		return err
	}
	q := "  The server at %s needs an API key. Enter it now?"
	if served.KeyRefused {
		q = "  The server at %s refuses its API key. Enter another now?"
	}
	if served.NeedsKey && p.Confirm(fmt.Sprintf(q, url), true) {
		self("auth", "login", api.APIBackend)
		if served, err = client.ModelsServed(ctx); err != nil {
			return err
		}
	}
	if known.Model != "" {
		return useKnownModel(client, p, known, served)
	}
	set, err = client.GetSetting(api.ModelSetting)
	if err != nil {
		return err
	}
	keep := ""
	if now := set.ValueText; now != "" {
		keep = " [Enter keeps " + now + "]"
	}
	byName := "  Which model should " + edge.Nouns + " run on? Its name on the server (e.g. qwen3:8b)" + keep + ":"
	var model string
	switch {
	case served.Problem != "":
		fmt.Fprintln(w, "  "+words.Capitalize(served.Problem)+".")
		model = p.Ask(byName)
	case served.Listed && len(served.Models) > 0:
		fmt.Fprintln(w, "  Which model should "+edge.Nouns+" run on? The server has:")
		for i, id := range served.Models {
			fmt.Fprintf(w, "    %d. %s\n", i+1, id)
		}
		model = p.Pick("  Number or name"+keep+":", served.Models)
	case served.Listed:
		fmt.Fprintln(w, "  The server has no models yet (on Ollama, pull one in a terminal: `ollama pull qwen3:8b`).")
		model = p.Ask(byName)
	default:
		model = p.Ask(byName)
	}
	if model != "" {
		if _, err := client.SetSetting(api.ModelSetting, model); err != nil {
			return err
		}
	}
	return nil
}

func startKnown(cmd *cobra.Command, client *engine.Client, p *prompt, known api.KnownAPI, served llm.Served) (llm.Served, error) {
	if known.About != "" {
		fmt.Fprintln(p.out, "  "+known.About)
	}
	if len(known.Start) == 0 || served.Problem == "" || served.NeedsKey {
		return served, nil
	}
	var lines []string
	for _, args := range known.Start {
		lines = append(lines, strings.Join(args, " "))
	}
	commands := "`" + strings.Join(lines, " && ") + "`"
	if !p.Confirm("  "+known.App+" isn't running. Run "+commands+" now?", true) {
		fmt.Fprintln(p.out, "  Start it yourself: "+commands)
		return served, nil
	}
	for _, args := range known.Start {
		if err := runCommand(cmd, args[0], args[1:]...); err != nil {
			fmt.Fprintf(p.out, "  `%s` failed: %v. Once that's fixed, start it yourself: %s\n", strings.Join(args, " "), err, commands)
			return served, nil
		}
	}
	for deadline := time.Now().Add(startsWithin); ; {
		served, err := client.ModelsServed(cmd.Context())
		if err != nil || served.Problem == "" || served.NeedsKey || time.Now().After(deadline) {
			return served, err
		}
		time.Sleep(startsWithin / 40)
	}
}

const startsWithin = 20 * time.Second

func useKnownModel(client *engine.Client, p *prompt, known api.KnownAPI, served llm.Served) error {
	if _, err := client.SetSetting(api.ModelSetting, known.Model); err != nil {
		return err
	}
	switch {
	case served.Problem != "":
		fmt.Fprintln(p.out, "  "+words.Capitalize(served.Problem)+".")
	case served.Listed && !slices.Contains(served.Models, known.Model):
		fmt.Fprintf(p.out, "  Another server answers at %s, without the model %s: quit it, then start %s.\n", known.URL, known.Model, known.App)
	default:
		fmt.Fprintf(p.out, "  %s is running: your %s run on %s.\n", known.App, edge.Nouns, known.Model)
	}
	return nil
}

func runCommand(cmd *cobra.Command, name string, args ...string) error {
	c := exec.CommandContext(cmd.Context(), name, args...)
	c.Stdin, c.Stdout, c.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	return c.Run()
}

func runSelf(cmd *cobra.Command, args ...string) {
	exe, err := os.Executable()
	config, noConfig := configPath(cmd)
	if err = cmp.Or(err, noConfig); err == nil {
		err = runCommand(cmd, exe, append([]string{"--config", config}, args...)...)
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		fmt.Fprintln(cmd.ErrOrStderr(), "  ", err)
	}
}
