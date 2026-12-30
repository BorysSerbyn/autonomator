package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func hookFlag(cmd *cobra.Command, hook *string) {
	cmd.Flags().StringVar(hook, edge.ClockNoun, "", "whose memories")
	_ = cmd.MarkFlagRequired(edge.ClockNoun)
}

func newMemoryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "memory",
		Short: "What each " + edge.Noun + " should remember: mine to add; it only reads them",
		Long: "What I asked an LLM " + edge.Noun + " to remember, kept with it. Each of its runs gets all of them, through " +
			"the {{> memories}} partial. A run going on keeps the ones it started with.",
	}
	cmd.AddCommand(newMemoryListCmd(), newMemoryAddCmd(), newMemoryRmCmd(), newMemoryEditCmd(), newMemoryCompactCmd())
	return cmd
}

func newMemoryListCmd() *cobra.Command {
	var hook string
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List memories (all, or one " + edge.Noun + "'s with --" + edge.ClockNoun + ")",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			all, err := client.ListMemories(hook)
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), all)
			}
			if len(all) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No memories. Add one: "+product.Command+" memory add \"...\" --"+edge.ClockNoun+" <name>")
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tFOR\tMEMORY")
			for _, m := range all {
				fmt.Fprintf(tw, "%s\t%s\t%s\n", m.ID, m.Hook, m.Text)
			}
			return tw.Flush()
		}),
	}
	cmd.Flags().StringVar(&hook, edge.ClockNoun, "", "only this "+edge.Noun+"'s memories")
	jsonFlag(cmd.Flags(), []memory.Memory{})
	return cmd
}

func newMemoryAddCmd() *cobra.Command {
	var hook string
	cmd := &cobra.Command{
		Use:     "add <text>",
		Short:   "Give an LLM " + edge.Noun + " something to remember",
		Example: "  " + product.Command + " memory add \"The team's thread is in #eng-updates\" --" + edge.ClockNoun + " standup",
		Args:    cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			m, err := client.AddMemory(hook, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, m, fmt.Sprintf("Remembered for %s (%s).", m.Hook, m.ID))
		}),
	}
	hookFlag(cmd, &hook)
	jsonFlag(cmd.Flags(), memory.Memory{})
	return cmd
}

func newMemoryRmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm <id>",
		Short: "Forget a memory",
		Args:  cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			m, err := client.RemoveMemory(args[0])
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
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			m, err := client.EditMemory(args[0], args[1])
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
		Short: "Merge an " + edge.Noun + "'s duplicate and outdated memories, after showing you the result",
		Long: "Asks the model its runs use now to merge duplicates and drop memories later ones replaced, without " +
			"adding anything, shows what would change, and asks before saving (--yes without a terminal).",
		Args: cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			out, err := client.CompactMemories(cmd.Context(), hook)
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
			if err := client.SaveCompacted(hook, out.Before, out.After); err != nil {
				return err
			}
			out.Applied = true
			return emit(cmd, out, fmt.Sprintf("Saved: %d memories, from %d.", len(out.After), len(out.Before)))
		}),
	}
	hookFlag(cmd, &hook)
	cmd.Flags().BoolVar(&yes, "yes", false, "save without asking (after reviewing the result)")
	jsonFlag(cmd.Flags(), engine.CompactOutput{})
	return cmd
}

func describeCompact(cmd *cobra.Command, out engine.CompactOutput) {
	w := cmd.OutOrStdout()
	fmt.Fprintf(w, "Compacting memories for %s: %d → %d\n", out.Hook, len(out.Before), len(out.After))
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
