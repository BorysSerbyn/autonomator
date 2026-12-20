package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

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
	var backendOnly bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Guided setup: what only I can set up, such as the model backend, sign-ins, permissions and trusting " + edge.Nouns,
		Long: "In a terminal, asks for the model backend, then goes through each setup problem and asks before fixing " +
			"it. With --json it changes nothing: it lists the setup problems, each with its fix and the commands that " +
			"take it, for an LLM or a frontend guiding me. Run it again any time.",
		Annotations: map[string]string{annReadOnlyWith: "json"},
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			if wantsJSON(cmd) {
				ps, err := a.Setup()
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), views.Setup(ps))
			}
			if !isTerminal(os.Stdin) {
				return errors.New("setup asks questions: run it in a terminal, or see what's left with --json")
			}
			return setupInteractive(cmd, a, backendOnly)
		}),
	}
	jsonFlag(cmd.Flags(), views.SetupOutput{}).Usage = "list the setup problems and the commands that fix each, changing nothing"
	cmd.Flags().BoolVar(&backendOnly, "backend", false, "only choose the model backend (the installer runs it)")
	return cmd
}

func setupInteractive(cmd *cobra.Command, a *engine.App, backendOnly bool) error {
	w := cmd.OutOrStdout()
	p := newPrompt(cmd)
	self := func(args ...string) { runSelf(a, cmd.InOrStdin(), w, cmd.ErrOrStderr(), args...) }
	if _, err := a.Setup(); err != nil {
		return err
	}
	fmt.Fprintln(w, "Model backend")
	if err := setupBackend(cmd, a, p, self); err != nil || backendOnly {
		return err
	}
	ps, err := a.Setup()
	if err != nil {
		return err
	}
	for _, sp := range views.Setup(ps).Problems {
		fixProblem(cmd, p, self, sp)
	}
	if ps, err = a.Setup(); err != nil {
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

func setupBackend(cmd *cobra.Command, a *engine.App, p *prompt, self func(...string)) error {
	w := cmd.OutOrStdout()
	b, err := a.BackendReady()
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "  Now: "+views.Say(b.Status()))
	chosen, err := a.BackendChosen()
	switch {
	case err != nil:
		return err
	case chosen && b.Problem.IsZero():
		return nil
	}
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
		if _, err := a.SetSetting("llm.backend", choice); err != nil {
			return err
		}
		break
	}
	if b, err = a.BackendReady(); err != nil {
		return err
	}
	if b.Name == api.APIBackend {
		if err := setupAPI(cmd.Context(), a, p, self); err != nil {
			return err
		}
		if b, err = a.BackendReady(); err != nil {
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

func setupAPI(ctx context.Context, a *engine.App, p *prompt, self func(...string)) error {
	w := p.out
	vals, err := a.Settings()
	if err != nil {
		return err
	}
	url := vals.String(api.URLSetting)
	for {
		answer := p.Ask("  The model API's URL, Anthropic's or any OpenAI-compatible one [Enter keeps " + url + api.Note(url) + "]:")
		if answer == "" {
			break
		}
		if (api.OpenAICompat{BaseURL: answer}).CheckURL() != nil {
			fmt.Fprintf(w, "  %q isn't an http(s) URL, e.g. %s\n", answer, settings.OllamaURL)
			continue
		}
		if _, err := a.SetSetting(api.URLSetting, answer); err != nil {
			return err
		}
		url = answer
		break
	}
	if api.Protocol(url) == api.AnthropicProtocol {
		return nil
	}
	models := func() ([]string, bool, error) {
		g, err := api.Load(a.LLMEnv())
		if err != nil {
			return nil, false, err
		}
		return g.Server().Models(ctx)
	}
	ids, listed, err := models()
	var needsKey *api.NeedsKeyError
	q := "  The server at %s needs an API key. Enter it now?"
	if errors.As(err, &needsKey) && needsKey.Refused {
		q = "  The server at %s refuses its API key. Enter another now?"
	}
	if needsKey != nil && p.Confirm(fmt.Sprintf(q, needsKey.BaseURL), true) {
		self("auth", "login", api.APIBackend)
		ids, listed, err = models()
	}
	keep := ""
	if now := vals.String(api.ModelSetting); now != "" {
		keep = " [Enter keeps " + now + "]"
	}
	byName := "  Which model should " + edge.Nouns + " run on? Its name on the server (e.g. qwen3:8b)" + keep + ":"
	var model string
	switch {
	case err != nil:
		fmt.Fprintln(w, "  "+words.Capitalize(err.Error())+".")
		model = p.Ask(byName)
	case listed && len(ids) > 0:
		fmt.Fprintln(w, "  Which model should "+edge.Nouns+" run on? The server has:")
		for i, id := range ids {
			fmt.Fprintf(w, "    %d. %s\n", i+1, id)
		}
		model = p.Pick("  Number or name"+keep+":", ids)
	case listed:
		fmt.Fprintln(w, "  The server has no models yet (on Ollama, pull one in a terminal: `ollama pull qwen3:8b`).")
		model = p.Ask(byName)
	default:
		model = p.Ask(byName)
	}
	if model != "" {
		if _, err := a.SetSetting(api.ModelSetting, model); err != nil {
			return err
		}
	}
	return nil
}

func runSelf(a *engine.App, in io.Reader, out, errOut io.Writer, args ...string) {
	exe, err := os.Executable()
	if err == nil {
		c := exec.Command(exe, append([]string{"--config", a.Layout.Config()}, args...)...)
		c.Stdin, c.Stdout, c.Stderr = in, out, errOut
		err = c.Run()
	}
	a.Reread()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		fmt.Fprintln(errOut, "  ", err)
	}
}
