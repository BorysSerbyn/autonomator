package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
)

type InstallOutput struct {
	Template string         `json:"template"`
	Kind     string         `json:"kind" jsonschema:"enum=routine,enum=hook,enum=stream,enum=app" desc:"Kind is what it installed."`
	Hook     string         `json:"routine" desc:"Hook is the name it's installed as, and Path its file."`
	Path     string         `json:"path"`
	Also     []engine.Added `json:"also,omitempty" desc:"Also is what was installed with it, from their templates, when they\nweren't there: the apps it needs, and the stream it listens to."`
}

func newTemplatesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "templates",
		Short: "Templates shipped with the app (" + edge.ClockNouns + ", streams, apps), to install as your own (as is, or to adapt)",
	}
	cmd.AddCommand(newTemplatesListCmd(), newTemplatesInstallCmd(), newTemplatesOutdatedCmd(), newTemplatesOverrideCmd(), newTemplatesSkipCmd())
	return cmd
}

func newTemplatesListCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:         "list",
		Annotations: readOnly(),
		Short:       "List templates for this OS (--all for every OS); a " + edge.ClockNoun + " on events comes with its stream, as one",
		Long: "Lists the templates to install. A template of a " + edge.ClockNoun + " on events and the stream template it listens to " +
			"are one entry, the " + edge.ClockNoun + "'s: with lists the templates it brings, installed with it while they aren't (a stream's " +
			"parameters are among the " + edge.ClockNoun + "'s while it isn't installed, and it isn't listed on its own; an app it needs is " +
			"listed on its own too); `templates install <stream>` still installs a stream alone.",
		Args: cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			facts, err := a.Templates(all)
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
			fmt.Fprintln(tw, "TEMPLATE\tVERSION\tKIND\tPARAMETERS\tPLATFORMS\tBACKENDS\tINSTALLED\tDESCRIPTION")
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
				backends := strings.Join(r.Backends, ",")
				if backends == "" {
					backends = "all"
				}
				if r.Folder() {
					backends = "-"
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
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, orDash(r.Version), r.Kind, orDash(strings.Join(params, ", ")), platforms, backends, installed, description)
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
	var as string
	var sets []string
	cmd := &cobra.Command{
		Use:   "install <template>",
		Short: "Install a template: a " + edge.ClockNoun + ", a stream or an app; it starts off and untrusted",
		Long: "A " + edge.ClockNoun + " template is copied into the " + edge.ClockNouns + " folder (never over an existing " + edge.ClockNoun + "), its " +
			"parameter values stored as " + edge.ClockNouns + ".<name>.params.<param> settings. A " + edge.ClockNoun + ", stream or app template folder is " +
			"added as `" + edge.Tree + " create` or `streams add` would add it, its parameter values " +
			"filled into its description file, and its executable built first when it ships as source (the build's " +
			"toolchain must be installed). The stream of a " + edge.ClockNoun + " on events is installed with it from its template when it isn't there. " +
			"Each starts off and untrusted (turn it on with `" + edge.Tree + " trust <name> --resume`). " +
			"Values come from --set, then the template's defaults; required ones without a value are asked for (or an " +
			"error, without a terminal).",
		Example: "  " + product.Command + " templates install projects/acme/standup\n" +
			"  " + product.Command + " templates install personal/digest --set lookback=72h",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			plan, err := a.PlanTemplate(args[0], as)
			if err != nil {
				return err
			}
			values, err := paramValues(plan.Params, plan.Name, sets, cmd.InOrStdin(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			return installTemplate(cmd, a, plan, values)
		}),
	}
	cmd.Flags().StringVar(&as, "as", "", edge.ClockNoun+" name (default: the template's name)")
	cmd.Flags().StringArrayVar(&sets, "set", nil, "a parameter value, param=value (repeatable)")
	jsonFlag(cmd.Flags(), InstallOutput{})
	return cmd
}

func paramValues(params []prompts.Param, hook string, sets []string, in io.Reader, prompt io.Writer) (map[string]string, error) {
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
		if _, err := p.Setting(hook).Parse(v); err != nil {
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
			if _, err := p.Setting(hook).Parse(v); err != nil {
				fmt.Fprintln(prompt, err)
				continue
			}
			values[p.Name] = v
			break
		}
	}
	return values, nil
}

func installTemplate(cmd *cobra.Command, a *engine.App, plan engine.TemplatePlan, values map[string]string) error {
	t := plan.Template
	if t.Build != nil && !wantsJSON(cmd) {
		fmt.Fprintf(cmd.ErrOrStderr(), "Building %s (%s)…\n", t.ID, strings.Join(t.Build.Command, " "))
	}
	added, warning, err := a.InstallTemplate(cmd.Context(), store.Writers(), plan, values, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	warn(cmd, said.So("text", warning))
	last := added[len(added)-1]
	out := InstallOutput{Template: t.ID, Kind: t.Kind, Hook: last.Name, Path: last.Path, Also: added[:len(added)-1]}
	if wantsJSON(cmd) {
		return writeJSON(cmd.OutOrStdout(), out)
	}
	w := cmd.OutOrStdout()
	if t.Description != "" {
		fmt.Fprintf(w, "%s: %s\n", t.ID, t.Description)
	}
	for _, x := range added {
		fmt.Fprintln(w, views.Say(x.Text))
	}
	return nil
}

func warnTemplates(cmd *cobra.Command) {
	for _, err := range engine.TemplateProblems() {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping %v\n", views.Worded(err))
	}
}
