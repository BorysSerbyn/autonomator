package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func hookFlag(cmd *cobra.Command, hook *string, verb string) {
	cmd.Flags().StringVar(hook, vocabulary.ClockNoun, "", verb+" a "+vocabulary.ClockNoun+"'s own memories (default: those every "+vocabulary.ClockNoun+" gets)")
}

func newMemoryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "memory",
		Short: "What " + vocabulary.ClockNouns + " should remember: mine to add; " + vocabulary.ClockNouns + " only read them",
		Long: "Memories are plain files in the data folder: memories/_global.md for every " + vocabulary.ClockNoun + ", " +
			"memories/<" + vocabulary.ClockNoun + ">.md for one, one memory per \"- \" line (edit them by hand too). A run gets the " +
			"global ones and its " + vocabulary.ClockNoun + "'s through the {{> memories}} partial.",
	}
	cmd.AddCommand(newMemoryListCmd(), newMemoryAddCmd(), newMemoryRmCmd(), newMemoryEditCmd(), newMemoryCompactCmd())
	return cmd
}

func newMemoryListCmd() *cobra.Command {
	var hook string
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List memories (all, or one " + vocabulary.ClockNoun + "'s with --" + vocabulary.ClockNoun + ")",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			all, err := a.ListMemories(hook)
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), all)
			}
			if len(all) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No memories. Add one: "+product.Command+" memory add \"...\" [--"+vocabulary.ClockNoun+" <name>]")
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tFOR\tMEMORY")
			for _, m := range all {
				fmt.Fprintf(tw, "%s\t%s\t%s\n", m.ID, memory.ScopeName(m.Hook), m.Text)
			}
			return tw.Flush()
		}),
	}
	hookFlag(cmd, &hook, "list")
	jsonFlag(cmd.Flags(), []memory.Memory{})
	return cmd
}

func newMemoryAddCmd() *cobra.Command {
	var hook string
	cmd := &cobra.Command{
		Use:     "add <text>",
		Short:   "Remember something (for every " + vocabulary.ClockNoun + ", or one with --" + vocabulary.ClockNoun + ")",
		Example: "  " + product.Command + " memory add \"The team's thread is in #eng-updates\" --" + vocabulary.ClockNoun + " standup",
		Args:    cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			m, err := a.AddMemory(hook, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, m, fmt.Sprintf("Remembered for %s (%s).", memory.ScopeName(m.Hook), m.ID))
		}),
	}
	hookFlag(cmd, &hook, "add to")
	jsonFlag(cmd.Flags(), memory.Memory{})
	return cmd
}

func newMemoryRmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm <id>",
		Short: "Forget a memory",
		Args:  cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			m, err := a.Memories().Remove(args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Forgot %q.\n", m.Text)
			return nil
		}),
	}
}

func newMemoryEditCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "edit <id> <text>",
		Short: "Change a memory's text",
		Args:  cobra.ExactArgs(2),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			m, err := a.Memories().Edit(args[0], args[1])
			if err != nil {
				return err
			}
			return emit(cmd, m, fmt.Sprintf("Changed (now %s).", m.ID))
		}),
	}
	jsonFlag(cmd.Flags(), memory.Memory{})
	return cmd
}

func newMemoryCompactCmd() *cobra.Command {
	var hook string
	var yes bool
	cmd := &cobra.Command{
		Use:   "compact",
		Short: "Merge duplicate and outdated memories, after showing you the result",
		Long: "Asks the model (llm.backend) to merge duplicates and drop memories later ones replaced, without " +
			"adding anything, shows what would change, and asks before saving (--yes without a terminal).",
		Annotations: map[string]string{annNotReadOnly: "memories are mine"},
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			out, err := a.CompactMemories(cmd.Context(), hook)
			if err != nil {
				return err
			}
			if len(out.Before) < 2 {
				return emit(cmd, out, "Nothing to compact.")
			}
			if slices.Equal(out.After, out.Before) {
				return emit(cmd, out, "Nothing to merge or drop.")
			}
			if !wantsJSON(cmd) {
				describeCompact(cmd, out)
			}
			if !yes {
				if !isTerminal(os.Stdin) {
					return errors.New("compacting is your decision: run it in a terminal, or add --yes after reviewing the above")
				}
				if !newPrompt(cmd).Confirm("\nSave this?", false) {
					return errors.New("not saved")
				}
			}
			if err := a.Memories().Replace(hook, out.After); err != nil {
				return err
			}
			out.Applied = true
			return emit(cmd, out, fmt.Sprintf("Saved: %d memories, from %d.", len(out.After), len(out.Before)))
		}),
	}
	hookFlag(cmd, &hook, "compact")
	cmd.Flags().BoolVar(&yes, "yes", false, "save without asking (after reviewing the result)")
	jsonFlag(cmd.Flags(), engine.CompactOutput{})
	return cmd
}

func describeCompact(cmd *cobra.Command, out engine.CompactOutput) {
	w := cmd.OutOrStdout()
	fmt.Fprintf(w, "Compacting memories for %s: %d → %d\n", memory.ScopeName(out.Hook), len(out.Before), len(out.After))
	for _, b := range out.Before {
		if !slices.Contains(out.After, b) {
			fmt.Fprintf(w, "  - %s\n", b)
		}
	}
	for _, a := range out.After {
		if !slices.Contains(out.Before, a) {
			fmt.Fprintf(w, "  + %s\n", a)
		}
	}
}
