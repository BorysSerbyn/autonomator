package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func newSetupCmd() *cobra.Command {
	var backendOnly bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Guided first run: templates, the model backend, sign-ins, and turning " + edge.ClockNouns + " on",
		Long: "In a terminal, walks through each step and asks before doing anything. With --json it changes " +
			"nothing: it lists the steps, what's done, what to ask, and the commands that do each one, for an LLM " +
			"or a frontend guiding me. Run it again any time; done steps are skipped.",
		Annotations: map[string]string{annReadOnlyWith: "json", annNotReadOnly: "setting up the app is mine"},
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			if wantsJSON(cmd) {
				out, err := a.Setup()
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), views.Setup(out))
			}
			if !isTerminal(os.Stdin) {
				return errors.New("setup asks questions: run it in a terminal, or see the steps with --json")
			}
			return setupInteractive(cmd, a, backendOnly)
		}),
	}
	jsonFlag(cmd.Flags(), views.SetupOutput{}).Usage = "list the steps and the commands for each, changing nothing"
	cmd.Flags().BoolVar(&backendOnly, "backend", false, "only the model backend step (the installer runs it)")
	return cmd
}

func setupInteractive(cmd *cobra.Command, a *engine.App, backendOnly bool) error {
	w := cmd.OutOrStdout()
	p := newPrompt(cmd)
	self := func(args ...string) { runSelf(a, cmd.InOrStdin(), w, cmd.ErrOrStderr(), args...) }
	if backendOnly {
		fmt.Fprintln(w, "Model backend")
		return setupBackend(cmd, a, p, self)
	}

	fmt.Fprintln(w, "Setting up "+product.Name+". Nothing changes without your yes.")

	fmt.Fprintln(w, "\n1. Templates")
	if err := setupTemplates(a, p, self); err != nil {
		fmt.Fprintln(w, "  Skipped:", err)
	}

	fmt.Fprintln(w, "\n2. Model backend")
	if err := setupBackend(cmd, a, p, self); err != nil {
		return err
	}

	fmt.Fprintln(w, "\n3. "+edge.ClockTitles+" and sign-ins")
	steps, err := a.Setup()
	if err != nil {
		return err
	}
	ran := map[string]bool{}
	for _, s := range steps.Steps {
		if !s.Done {
			doStep(cmd, p, self, views.Step(s), ran)
		}
	}

	final, err := a.Setup()
	if err != nil {
		return err
	}
	if final.Done {
		fmt.Fprintln(w, "\nAll set. `"+product.Command+" "+edge.Tree+" list` shows your "+edge.Tree+"; `"+product.Command+" doctor` explains a red light.")
		return nil
	}
	fmt.Fprintln(w, "\nStill to do (run `"+product.Command+" setup` again any time):")
	for _, s := range views.Setup(final).Steps {
		if !s.Done && !s.Optional {
			fmt.Fprintf(w, "  - %s: %s\n", s.Title, s.Status)
		}
	}
	return nil
}

func doStep(cmd *cobra.Command, p *prompt, self func(...string), s views.SetupStep, ran map[string]bool) {
	fmt.Fprintf(cmd.OutOrStdout(), "  %s: %s\n", s.Title, s.Status)
	asked := s.Auto || s.Ask == ""
	for _, a := range s.Actions {
		if key := strings.Join(a.Command, " "); !ran[key] {
			ran[key] = true
			if a.Name == "review" {
				continue
			}
			if a.Review {
				self(slices.DeleteFunc(slices.Clone(a.Command), func(arg string) bool { return arg == "--yes" })...)
				continue
			}
			if !asked && !readOnlyCommand(cmd.Root(), a.Command) {
				if !p.Confirm("  "+s.Ask, true) {
					return
				}
				asked = true
			}
			self(a.Command...)
		}
	}
}

func readOnlyCommand(root *cobra.Command, args []string) bool {
	c, rest, err := root.Find(args)
	if err != nil {
		return false
	}
	flag := c.Annotations[annReadOnlyWith]
	return isReadOnly(c) || flag != "" && slices.Contains(rest, "--"+flag)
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
	fmt.Fprintln(w, "  Which backend should run your "+edge.ClockNouns+"?")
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
		if _, err := a.SetSetting("llm.backend", choice); err != nil {
			fmt.Fprintf(w, "  %q isn't one of them: a number from 1 to %d, or a name\n", choice, len(def.Enum))
			continue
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
	if st, ok, err := a.MCPStep(); err != nil {
		return err
	} else if ok && !st.Done {
		fmt.Fprintln(w, "  Connecting "+strings.TrimSuffix(st.Title, " connection")+" to "+product.Command+"'s MCP server:")
		self("mcp", "connect")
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
	byName := "  Which model should " + edge.ClockNouns + " run on? Its name on the server (e.g. qwen3:8b)" + keep + ":"
	var model string
	switch {
	case err != nil:
		fmt.Fprintln(w, "  "+words.Capitalize(err.Error())+".")
		model = p.Ask(byName)
	case listed && len(ids) > 0:
		fmt.Fprintln(w, "  Which model should "+edge.ClockNouns+" run on? The server has:")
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

func setupTemplates(a *engine.App, p *prompt, self func(...string)) error {
	w := p.out
	facts, err := a.Templates(false)
	if err != nil {
		return err
	}
	rows := views.Templates(facts)
	list := make([]templates.Template, 0, len(rows))
	for _, t := range rows {
		list = append(list, t.Template)
	}
	mine := map[string]bool{}
	if projects := templates.Projects(list); len(projects) > 0 {
		fmt.Fprintln(w, "  Projects with their own templates:")
		for i, p := range projects {
			fmt.Fprintf(w, "  %d. %s\n", i+1, p)
		}
		for _, n := range pickNumbers(w, p.Ask("  Which do you work on? Numbers, comma-separated (Enter for none):"), len(projects)) {
			mine[projects[n]] = true
		}
	}
	var offer []views.TemplateInfo
	for _, t := range rows {
		if t.Installable() && (t.Project == "" || mine[t.Project]) {
			offer = append(offer, t)
		}
	}
	if len(rows) == 0 {
		fmt.Fprintln(w, "  No templates to offer. Write an "+edge.Noun+" of your own with `"+product.Command+" "+edge.Tree+" create`.")
		return nil
	}
	if len(offer) == 0 {
		fmt.Fprintln(w, "  No templates to offer: those for your projects are installed.")
		return nil
	}
	fmt.Fprintln(w, "  Templates for your projects, and for any project:")
	for i, t := range offer {
		fmt.Fprintf(w, "  %d. %s: %s\n", i+1, t.ID, oneLine(t.Description, 80))
	}
	for _, n := range pickNumbers(w, p.Ask("  Install which? Numbers, comma-separated (Enter for none):"), len(offer)) {
		self("templates", "install", offer[n].ID)
	}
	return nil
}

func pickNumbers(w io.Writer, answer string, n int) []int {
	var out []int
	for _, f := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		i, err := strconv.Atoi(f)
		if err != nil || i < 1 || i > n {
			fmt.Fprintf(w, "  %q isn't one of the numbers; skipped\n", f)
			continue
		}
		out = append(out, i-1)
	}
	return out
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
