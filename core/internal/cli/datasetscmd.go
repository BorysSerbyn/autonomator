package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type DatasetFileChange struct {
	Dataset string `json:"dataset"`
	File    string `json:"file" desc:"File is the path in the dataset of the file written or deleted."`
}

func newDatasetsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "datasets",
		Short: "Datasets: files that " + edge.Nouns + " share, each kind with its own rules for what fits",
		Long: "A dataset is described by its dataset.yaml: each kind of file it keeps, where it goes, what fits in it and how long " +
			"it's kept. It's used only through `" + product.Command + " datasets files`, which refuses what doesn't fit, whoever asks. " +
			"The rest it does by itself, once trusted: it deletes what's past its time, converts what's in it to a new version, and sets aside what got around it. " +
			"How to write one, and how a program or a plugin uses it: `" + product.Command + " guide datasets`.",
	}
	files := &cobra.Command{
		Use:   "files",
		Short: "List, read, write and delete what's in a dataset",
	}
	files.AddCommand(newDatasetFilesListCmd(), newDatasetFilesReadCmd(), newDatasetFilesWriteCmd(), newDatasetFilesDeleteCmd())
	cmd.AddCommand(newDatasetsListCmd(), newDatasetsShowCmd(), newDatasetsAddCmd(false), newDatasetsAddCmd(true), newDatasetsRemoveCmd(), newDatasetsTrustCmd(), files)
	return cmd
}

func newDatasetsListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List datasets: their version, trust, and what relies on them",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			all, err := client.ListDatasets()
			if err != nil {
				return err
			}
			warnBroken(cmd, all.Broken)
			rows := views.Datasets(all.Rows)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No datasets. Add one with `%s datasets add <name> --from <folder>/%s` (`%s guide datasets`).\n",
					product.Command, datasets.File, product.Command)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tVERSION\tTRUSTED\tUSED BY\tPROBLEMS")
			for _, d := range rows {
				fmt.Fprintf(tw, "%s\t%d\t%v\t%s\t%s\n", d.Name, d.Version, d.Trusted, cmp.Or(dependentsText(d.Dependents), "-"), cmp.Or(problemsSaid(d.Problems), "-"))
			}
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), []views.DatasetView{})
	return cmd
}

func newDatasetsShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "show <dataset>",
		Short:       "Show a dataset: its dataset.yaml, trust, and where its files are",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			f, err := client.DatasetView(args[0])
			if err != nil {
				return err
			}
			out := views.Dataset(f)
			text := fmt.Sprintf("%s (%s)\n  version   %d\n  trusted   %v\n  used by   %s\n  files     %s\n", out.Name, out.Path, out.Version,
				out.Trusted, cmp.Or(dependentsText(out.Dependents), "-"), out.Folder)
			return emit(cmd, out, text+problemLines(out.Problems)+"\n"+strings.TrimRight(out.Source, "\n"))
		}),
	}
	jsonFlag(cmd.Flags(), views.DatasetView{})
	return cmd
}

func newDatasetsAddCmd(update bool) *cobra.Command {
	var from string
	use, short := "add <dataset>", "Add a dataset from its dataset.yaml; it can be used once trusted"
	if update {
		use, short = "update <dataset>", "Replace a dataset's dataset.yaml and migrate script; it needs trusting again"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: "--from is the dataset's description file, dataset.yaml, which is copied into the app's datasets folder, with its migrate " +
			"script if it has one. Its files are " +
			"kept elsewhere (`" + product.Command + " datasets show <dataset>` says where), so replacing or removing its description " +
			"never deletes them. Nothing can read or write it until it's trusted (`" + product.Command + " datasets trust <dataset>`). " +
			"Only you add a dataset, from a terminal.",
		Example: "  " + product.Command + " datasets add notes --from ./notes/dataset.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			name := args[0]
			if from == "" || from == "-" {
				return errors.New("a dataset is added from its description file's path (--from <path>/" + datasets.File + "), in a terminal")
			}
			d, err := own.Add(cmd.Context(), engine.Datasets, name, from, update)
			if err != nil {
				return err
			}
			out := Change{Name: name, Path: d.Path}
			if !update {
				return emit(cmd, out, fmt.Sprintf("Added the dataset %s (%s), not trusted: trust it with %s datasets trust %s",
					name, d.Path, product.Command, name))
			}
			text := fmt.Sprintf("Updated the dataset %s (%s).", name, d.Path)
			if v, err := own.DatasetView(name); err == nil {
				for _, p := range v.Problems {
					text += " " + words.Capitalize(p.Text) + "."
				}
			}
			return emit(cmd, out, text)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the dataset's description file")
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newDatasetsRemoveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <dataset>",
		Short: "Remove a dataset: its dataset.yaml and trust; its files stay, and nothing deletes them any more",
		Args:  cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			d, err := client.Delete(engine.Datasets, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, Change{Name: args[0], Path: d.Path}, views.Say(d.Text))
		}),
	}
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newDatasetsTrustCmd() *cobra.Command {
	var yes, check bool
	cmd := &cobra.Command{
		Use:   "trust <dataset>",
		Short: "Review what a dataset keeps, and trust it",
		Long: "Shows each kind of file it keeps, where and for how long, its migrate script (its checksum), and what changed since you last trusted it, then asks. " +
			"Any change to its dataset.yaml takes the trust away. Trusting what uses it (a program, or an " + edge.Noun +
			" with a plugin that does) trusts it too.",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			name := args[0]
			r, err := client.ReviewTrust(engine.Datasets, name)
			if err != nil {
				return err
			}
			view := func() (any, error) {
				v, err := client.DatasetView(name)
				return views.Dataset(v), err
			}
			return trustFlow(cmd, client, engine.Datasets, name, r, trusting{yes: yes, check: check, what: " to keep these files", view: view,
				describe: func() error {
					v, err := client.DatasetView(name)
					if err == nil && !wantsJSON(cmd) {
						describeDataset(cmd.OutOrStdout(), views.Dataset(v))
					}
					return err
				}})
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing it)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it keeps and what changed; trust nothing")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	jsonFlag(cmd.Flags(), views.DatasetView{})
	return cmd
}

func describeDataset(w io.Writer, out views.DatasetView) {
	fmt.Fprintf(w, "The dataset %s, version %d, keeps:\n", out.Name, out.Version)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, f := range out.Keeps {
		fmt.Fprintf(tw, "  %s\t%s\n", f.Label, f.Text)
	}
	if m := out.Migrate; m != nil {
		fmt.Fprintf(tw, "  migrate\t%s, which converts the files of an earlier version\n  sha-256\t%s\n", m.Path, m.Checksum)
	}
	fmt.Fprintf(tw, "  as\t%s\n", out.Path)
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "Since you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}

func newDatasetFilesListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <dataset> [<pattern>]",
		Short: "List a dataset's files: their kind, size and when they were last written",
		Long: "Lists every file the dataset keeps, by path, or only those whose path is like the pattern, where * is anything " +
			"but a /. A file it has no kind for isn't listed.",
		Example:     "  " + product.Command + " datasets files list notes 'days/2026-01-*.json' --json",
		Annotations: readOnly(),
		Args:        cobra.RangeArgs(1, 2),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			like := ""
			if len(args) > 1 {
				like = args[1]
			}
			rows, err := client.ListDatasetFiles(args[0], like)
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "FILE\tKIND\tBYTES\tWRITTEN")
			for _, f := range rows {
				fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", f.Path, f.Kind, f.Size, words.When(f.ModifiedAt, time.Now()))
			}
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), []datasets.Entry{})
	return cmd
}

func newDatasetFilesReadCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "read <dataset> <file>",
		Short:       "Print a dataset's file, as it was written",
		Long:        "Prints the file as it was written, which is JSON. One that doesn't fit the dataset (something else changed it) is refused, saying why.",
		Example:     "  " + product.Command + " datasets files read notes days/2026-01-31.json",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(2),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			content, err := client.ReadDatasetFile(args[0], args[1])
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(content)
			return err
		}),
	}
}

func newDatasetFilesWriteCmd() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Use:   "write <dataset> <file>",
		Short: "Write a file to a dataset, if it fits",
		Long: "Writes the JSON it's given on stdin, or in the file at --from, to a path in the dataset, over what's there. It's " +
			"refused, saying why, if no kind of file the dataset keeps goes there, or if it doesn't fit that kind's schema.",
		Example: "  " + product.Command + " datasets files write notes days/2026-01-31.json --from ./today.json",
		Args:    cobra.ExactArgs(2),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			var content []byte
			var err error
			if from == "" || from == "-" {
				content, err = io.ReadAll(cmd.InOrStdin())
			} else {
				content, err = os.ReadFile(from)
			}
			if err != nil {
				return err
			}
			if err := client.WriteDatasetFile(cmd.Context(), args[0], args[1], content); err != nil {
				return err
			}
			return emit(cmd, DatasetFileChange{Dataset: args[0], File: args[1]}, fmt.Sprintf("Wrote %s in %s.", args[1], args[0]))
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "read the content from this path, rather than from stdin (- for stdin)")
	jsonFlag(cmd.Flags(), DatasetFileChange{})
	return cmd
}

func newDatasetFilesDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <dataset> <file>",
		Short: "Delete one file of a dataset",
		Args:  cobra.ExactArgs(2),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			if err := client.DeleteDatasetFile(cmd.Context(), args[0], args[1]); err != nil {
				return err
			}
			return emit(cmd, DatasetFileChange{Dataset: args[0], File: args[1]}, fmt.Sprintf("Deleted %s from %s.", args[1], args[0]))
		}),
	}
	jsonFlag(cmd.Flags(), DatasetFileChange{})
	return cmd
}
