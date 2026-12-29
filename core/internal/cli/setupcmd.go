package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func newSetupCmd() *cobra.Command {
	var backendOnly, watch bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Guided setup: what only I can set up, such as the model backend, sign-ins, permissions and trusting " + edge.Nouns,
		Long: "In a terminal, asks for the model backend, then goes through each setup problem and asks before fixing " +
			"it. With --json it changes nothing: it lists the setup problems, each with its fix and the commands that " +
			"take it, for an LLM or a frontend guiding me. Run it again any time.",
		Args: cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			if watch {
				ctx, say := eachOnALine(cmd.Context(), cmd.OutOrStdout())
				client.WatchSetup(ctx, sayOrWhyNot(say, views.Setup))
				return nil
			}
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
	watchFlag(cmd, &watch)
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
	there, err := client.Providers()
	if err != nil {
		return err
	}
	choices := backendChoices(there)
	fmt.Fprintln(w, "  Which backend should run your "+edge.Nouns+"?")
	for i, line := range engine.ChoiceLines(choices, "", "  ") {
		fmt.Fprintf(w, "    %d. %s\n", i+1, line)
	}
	var apis []string
	for _, k := range api.KnownAPIs {
		apis = append(apis, k.Name)
	}
	fmt.Fprintf(w, "  With %s: %s, or any other by its URL.\n", settings.ModelAPI, strings.Join(apis, "; "))
	enter := "[Enter keeps " + b.Name + "]"
	if !b.Chosen {
		enter = "[Enter: choose later]"
	}
	name := b.Name
	for {
		choice := strings.ToLower(p.Pick("  Number or name "+enter+":", choices.Enum))
		if choice == "" {
			break
		}
		if !slices.Contains(choices.Enum, choice) {
			fmt.Fprintf(w, "  %q isn't one of them: a number from 1 to %d, or a name\n", choice, len(choices.Enum))
			continue
		}
		if choice == settings.NoBackend {
			return needNoProvider(cmd, client)
		}
		if name = choice; choice == settings.ModelAPI {
			if name, err = addAPI(cmd, client, p, there, self); err != nil {
				return err
			}
		}
		break
	}
	if name == "" {
		return nil
	}
	if name != b.Name {
		if _, err := client.SetSetting(settings.BackendSetting, name); err != nil {
			return err
		}
	}
	if there, err = client.Providers(); err != nil {
		return err
	}
	if i := slices.IndexFunc(there, func(p engine.Provider) bool { return p.Name == name }); i >= 0 {
		if err := setupProvider(cmd, client, p, there[i], self); err != nil {
			return err
		}
	}
	sayWhatStaysOpen(w, there, b.Name, name)
	if b, err = client.BackendState(cmd.Context()); err != nil {
		return err
	}
	if b.SignIn != "" && p.Confirm("  "+words.Capitalize(views.Say(b.Problem))+". Sign in to "+b.SignIn+" now?", true) {
		self("auth", "login", b.SignIn)
	} else if !b.Problem.IsZero() {
		fmt.Fprintln(w, "  Still needed: "+views.Say(b.Problem))
	}
	return nil
}

func needNoProvider(cmd *cobra.Command, client *engine.Client) error {
	if _, err := client.ChangeSetting(settings.BackendSetting, "", true); err != nil {
		return err
	}
	if _, err := client.SetSetting(settings.NeedsProvider, "false"); err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), "  Only programs and streams run then, until there's a provider (`"+product.Command+" setup --backend`).")
	return nil
}

func backendChoices(there []engine.Provider) settings.Setting {
	choices := settings.Setting{EnumHelp: map[string]string{}}
	add := func(name, help string) {
		if i := slices.IndexFunc(there, func(p engine.Provider) bool { return p.Name == name }); i >= 0 && !there[i].Enabled {
			help += " (disabled)"
		}
		choices.Enum, choices.EnumHelp[name] = append(choices.Enum, name), help
	}
	another := settings.BackendHelp[settings.ModelAPI]
	for _, kind := range settings.BackendKinds() {
		if kind != settings.ModelAPI {
			add(kind, settings.BackendHelp[kind])
			continue
		}
		for _, p := range there {
			if p.Kind == kind {
				add(p.Name, api.Named(p.URL))
				another = "Another model API, added beside those above"
			}
		}
		add(kind, another)
	}
	if len(there) == 0 {
		add(settings.NoBackend, "No model: only programs and streams run")
	}
	return choices
}

func sayWhatStaysOpen(w io.Writer, there []engine.Provider, was, now string) {
	appOf := func(name string) string {
		if i := slices.IndexFunc(there, func(p engine.Provider) bool { return p.Name == name }); i >= 0 {
			return there[i].App
		}
		return ""
	}
	if app := appOf(was); app != "" && app != appOf(now) {
		fmt.Fprintf(w, "  %s may still be running, but it's no longer kept open. Its stop script quits it: `%s apps show %s` says where it is.\n", app, product.Command, app)
	}
}

func addAPI(cmd *cobra.Command, client *engine.Client, p *prompt, there []engine.Provider, self func(...string)) (added string, err error) {
	w := p.out
	fmt.Fprintln(w, "  Which model API?")
	var names []string
	for i, k := range api.KnownAPIs {
		names = append(names, k.Name)
		fmt.Fprintf(w, "    %d. %s\n", i+1, k.Name)
	}
	for {
		answer := p.Pick("  Number, or the URL of any OpenAI-compatible one [Enter: none]:", names)
		if answer == "" {
			return "", nil
		}
		known := api.KnownAPI{URL: answer, Connection: providers.NameFor(answer)}
		if i := slices.Index(names, answer); i >= 0 {
			known = api.KnownAPIs[i]
		}
		if (api.OpenAICompat{BaseURL: known.URL}).CheckURL() != nil {
			fmt.Fprintf(w, "  %q isn't an http(s) URL, e.g. %s\n", answer, api.OllamaURL)
			continue
		}
		if known.App != nil {
			if ready, err := prepareApp(cmd, client, p, known, self); err != nil {
				return "", err
			} else if !ready {
				continue
			}
		}
		if i := slices.IndexFunc(there, func(p engine.Provider) bool { return p.URL == known.URL }); i >= 0 {
			fmt.Fprintf(w, "  %s is that one already.\n", there[i].Name)
			return there[i].Name, nil
		}
		return addNamed(client, p, there, known)
	}
}

func addNamed(client *engine.Client, p *prompt, there []engine.Provider, known api.KnownAPI) (string, error) {
	free := providers.Free(known.Connection, func(name string) bool {
		return slices.ContainsFunc(there, func(p engine.Provider) bool { return p.Name == name })
	})
	for {
		answer := strings.ToLower(p.Ask("  What should it be called here? [Enter: " + free + "]:"))
		name := cmp.Or(answer, free)
		_, err := client.AddProvider(name, known.Fields(), false)
		if err == nil || answer == "" {
			return name, err
		}
		fmt.Fprintln(p.out, "  "+words.Capitalize(views.Worded(err).Error()))
	}
}

func setupProvider(cmd *cobra.Command, client *engine.Client, p *prompt, is engine.Provider, self func(...string)) error {
	w, ctx := p.out, cmd.Context()
	if !is.Enabled {
		if !p.Confirm("  "+is.Name+" is disabled. Enable it?", true) {
			return nil
		}
		if _, err := client.SetEnabled(engine.Providers, is.Name, true); err != nil {
			return err
		}
	}
	if len(is.Problems) > 0 || is.URL == "" || api.Protocol(is.URL) == api.AnthropicProtocol {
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
		if _, err := client.SetSetting(api.Setting(is.Name, api.ModelField), model); err != nil {
			return err
		}
	}
	return nil
}

func prepareApp(cmd *cobra.Command, client *engine.Client, p *prompt, known api.KnownAPI, self func(...string)) (ready bool, err error) {
	w, name := p.out, known.Needs()
	fmt.Fprintln(w, "  "+known.About)
	if _, missing := exec.LookPath(name); missing != nil {
		if !p.Confirm("  "+name+" isn't installed. Run `"+known.Install+"` now?", true) {
			return false, nil
		}
		if err := runShell(known.Install, cmd.InOrStdin(), w, cmd.ErrOrStderr()); err != nil {
			fmt.Fprintf(w, "  `%s` failed: %v\n", known.Install, err)
			return false, nil
		}
	}
	if _, err := client.AppView(name); err != nil {
		folder, err := os.MkdirTemp("", "app-")
		if err != nil {
			return false, err
		}
		defer func() { _ = os.RemoveAll(folder) }()
		if err := unpackScripts(known.App, folder); err != nil {
			return false, err
		}
		self("apps", "add", name, "--from", filepath.Join(folder, apps.File))
	}
	if v, err := client.AppView(name); err != nil {
		return false, nil
	} else if !v.Trusted {
		self("apps", "trust", name)
	}
	if v, err := client.AppView(name); err != nil || !v.Trusted {
		return false, nil
	}
	if err := client.OpenExternalApp(cmd.Context(), name); err != nil {
		fmt.Fprintf(w, "  %s can't be opened: %v\n", name, err)
		return false, nil
	}
	return true, nil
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
