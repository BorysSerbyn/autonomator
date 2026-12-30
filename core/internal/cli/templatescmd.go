package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type InstallOutput struct {
	Template string                 `json:"template"`
	Kind     string                 `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=stream,enum=app,enum=plugin,enum=dataset" desc:"Kind is what it installed."`
	Hook     string                 `json:"routine" desc:"Hook is the name it's installed as, and Path its file."`
	Path     string                 `json:"path"`
	Also     []engine.Added         `json:"also,omitempty" desc:"Also is what was installed with it, from their templates, since it\nneeds them and they weren't there."`
	Kept     []engine.KeptInstalled `json:"kept,omitempty" desc:"Kept is what it needs that was there already, and is left as it was."`
}

func newTemplatesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "templates",
		Short: "Templates shipped with the app (" + edge.Nouns + ", streams, apps, plugins, datasets), to install as your own (as is, or to adapt)",
	}
	cmd.AddCommand(newTemplatesListCmd(), newTemplatesInstallCmd(), newTemplatesOutdatedCmd(), newTemplatesOverrideCmd(), newTemplatesSkipCmd())
	return cmd
}

func newTemplatesListCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List templates for this OS (--all for every OS), each with what it brings",
		Long: "Lists the templates to install. Each brings the templates of everything it needs, itself or through another: " +
			"the " + edge.Nouns + " it relies on, its plugins, the datasets they use, its stream and its apps. with lists them; those that " +
			"aren't installed are installed with it, and their parameters are among its own. A stream or a dataset that comes with " +
			"another isn't listed on its own, but `templates install <stream>` still installs it alone.",
		Args: cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			facts, err := client.Templates(cmd.Context(), all)
			if err != nil {
				return err
			}
			rows := views.Templates(facts)
			warnTemplates(cmd)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No templates for %s.\n", prompts.Platform())
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "TEMPLATE\tVERSION\tKIND\tPARAMETERS\tPLATFORMS\tPROVIDERS\tINSTALLED\tDESCRIPTION")
			for _, r := range rows {
				var params []string
				for _, p := range r.Params {
					if p.Required {
						params = append(params, p.Name+"*")
					} else {
						params = append(params, p.Name)
					}
				}
				platforms := strings.Join(r.Platforms, ",")
				if platforms == "" {
					platforms = "all"
				}
				description := oneLine(r.Description, 60)
				for _, w := range r.With {
					if !w.Installed {
						description += " (comes with the " + w.Kind + " " + w.Name + ")"
					}
				}
				installed := "no"
				switch {
				case r.Installed && r.InstalledVersion != "":
					installed = r.InstalledVersion
				case r.Installed:
					installed = "yes"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, orDash(r.Version), r.Kind, orDash(strings.Join(params, ", ")), platforms, orDash(strings.Join(r.LLMProviders, ",")), installed, description)
			}
			_ = tw.Flush()
			fmt.Fprintln(out, "\n* required. Install with: "+product.Command+" templates install <template> [--as <name>] [--set param=value]")
			return nil
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "include templates for other operating systems")
	jsonFlag(cmd.Flags(), []views.TemplateInfo{})
	return cmd
}

func newTemplatesInstallCmd() *cobra.Command {
	var install func(*cobra.Command, []string) error
	var as string
	var sets []string
	cmd := &cobra.Command{
		Use:   "install [<template>]",
		Short: "Install a template and everything it needs: each starts off and untrusted",
		Long: "A prompt template is copied into the " + edge.Tree + " folder (never over an existing " + edge.Noun + "), its " +
			"parameter values stored as " + automations.Key("<name>", "params.<param>") + " settings. A template folder is " +
			"added as `" + edge.Tree + " create`, `streams add` and the like would add what it holds, its parameter values " +
			"filled into its description file, and its executable built first when it ships as source (the build's " +
			"toolchain must be installed). What it needs is installed first, from their templates: the " + edge.Nouns + " it relies on, its " +
			"plugins, datasets, stream and apps, itself or through each other. One that's there already is kept as it is. If one " +
			"can't be installed, those it installed are removed again (a dataset's files never are). " +
			"Each starts off and untrusted, and a plugin isn't tried: `" + edge.Tree + " trust <name> --resume` shows everything it needs, " +
			"trusts it all and turns on that one; the " + edge.Nouns + " it relies on are turned on with `" + edge.Tree + " resume <name>`, or all at once with `--resume-all` instead. " +
			"Values come from --set, then the template's defaults; required ones without a value are asked for (or an " +
			"error, without a terminal). With no template, in a terminal, it asks which projects I work on, then which " +
			"of their templates and those for any project to install (the installer runs it on a first install).",
		Example: "  " + product.Command + " templates install projects/acme/standup\n" +
			"  " + product.Command + " templates install personal/digest --set lookback=72h",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return withClient(pickTemplates)(cmd, args)
			}
			return install(cmd, args)
		},
	}
	install = withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
		plan, err := client.PlanTemplate(cmd.Context(), args[0], as)
		if err != nil {
			return err
		}
		values, err := paramValues(plan.Params, sets, cmd.InOrStdin(), cmd.ErrOrStderr())
		if err != nil {
			return err
		}
		return installTemplate(cmd, client, plan, values)
	})
	cmd.Flags().StringVar(&as, "as", "", edge.Noun+" name (default: the template's name)")
	cmd.Flags().StringArrayVar(&sets, "set", nil, "a parameter value, param=value (repeatable)")
	jsonFlag(cmd.Flags(), InstallOutput{})
	return cmd
}

func paramValues(params []prompts.Param, sets []string, in io.Reader, prompt io.Writer) (map[string]string, error) {
	byName := map[string]prompts.Param{}
	for _, p := range params {
		byName[p.Name] = p
	}
	values := map[string]string{}
	for _, kv := range sets {
		k, v, ok := strings.Cut(kv, "=")
		p, known := byName[k]
		if !ok || !known {
			return nil, fmt.Errorf("--set %q: want param=value, with param one of the template's parameters", kv)
		}
		if _, err := p.Setting("").Parse(v); err != nil {
			return nil, err
		}
		values[k] = v
	}
	var missing []prompts.Param
	for _, p := range params {
		if _, set := values[p.Name]; !set && p.Required {
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		return values, nil
	}
	if f, ok := in.(*os.File); !ok || !isTerminal(f) {
		var names []string
		for _, p := range missing {
			names = append(names, p.Name)
		}
		return nil, fmt.Errorf("required parameters without a value: %s (use --set param=value)", strings.Join(names, ", "))
	}
	r := bufio.NewReader(in)
	for _, p := range missing {
		for {
			fmt.Fprintf(prompt, "%s (%s", p.Name, p.Type)
			if p.Description != "" {
				fmt.Fprintf(prompt, ": %s", p.Description)
			}
			fmt.Fprint(prompt, "): ")
			line, err := r.ReadString('\n')
			if err != nil && line == "" {
				return nil, err
			}
			v := strings.TrimSpace(line)
			if _, err := p.Setting("").Parse(v); err != nil {
				fmt.Fprintln(prompt, err)
				continue
			}
			values[p.Name] = v
			break
		}
	}
	return values, nil
}

func installTemplate(cmd *cobra.Command, client *engine.Client, plan engine.TemplatePlan, values map[string]string) error {
	t := plan.Template
	if t.Build != nil && !wantsJSON(cmd) {
		fmt.Fprintf(cmd.ErrOrStderr(), "Building %s (%s)…\n", t.ID, strings.Join(t.Build.Command, " "))
	}
	added, done, err := client.InstallTemplate(cmd.Context(), plan, values, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	for _, w := range done.Warnings {
		warn(cmd, said.T(w))
	}
	last := added[len(added)-1]
	out := InstallOutput{Template: t.ID, Kind: t.Kind, Hook: last.Name, Path: last.Path, Also: added[:len(added)-1], Kept: done.Kept}
	if wantsJSON(cmd) {
		return writeJSON(cmd.OutOrStdout(), out)
	}
	w := cmd.OutOrStdout()
	if t.Description != "" {
		fmt.Fprintf(w, "%s: %s\n", t.ID, t.Description)
	}
	for _, k := range done.Kept {
		fmt.Fprintf(w, "Kept the %s %s, which was there already.\n", k.Kind, k.Name)
		if k.Another {
			fmt.Fprintf(w, "  It isn't the one %s brings: check that it does what %s needs.\n", t.ID, last.Name)
		}
	}
	var off []string
	for _, x := range added {
		fmt.Fprintln(w, views.Say(x.Text))
	}
	for _, x := range out.Also {
		if x.Off {
			off = append(off, x.Name)
		}
	}
	if len(off) > 0 {
		fmt.Fprintf(w, "That trusts what it relies on too, but leaves %s off, and it won't run until all of it is on. To turn it all on at once, run this instead:\n  %s %s trust %s --resume-all\n", strings.Join(off, ", "), product.Command, edge.Tree, last.Name)
	}
	return nil
}

func warnTemplates(cmd *cobra.Command) {
	for _, err := range engine.TemplateProblems() {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", views.Worded(err))
	}
}

func pickTemplates(cmd *cobra.Command, client *engine.Client, _ []string) error {
	if !isTerminal(os.Stdin) {
		return errors.New("name the template to install: `" + product.Command + " templates list` lists them")
	}
	p := newPrompt(cmd)
	self := func(args ...string) { runSelf(cmd, args...) }
	w := p.out
	facts, err := client.Templates(cmd.Context(), false)
	if err != nil {
		return err
	}
	rows := withoutThePages(views.Templates(facts))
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

func withoutThePages(rows []views.TemplateInfo) []views.TemplateInfo {
	ofAPage := map[string]bool{}
	for _, p := range product.Pages {
		for _, id := range p.Templates {
			ofAPage[id] = true
		}
	}
	brought := map[string]bool{}
	for _, t := range rows {
		for _, w := range t.With {
			brought[w.ID] = brought[w.ID] || ofAPage[t.ID]
		}
	}
	return slices.DeleteFunc(rows, func(t views.TemplateInfo) bool { return ofAPage[t.ID] || brought[t.ID] })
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
