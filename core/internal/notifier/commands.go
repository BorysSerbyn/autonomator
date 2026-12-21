package notifier

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func NewCommand() *cobra.Command {
	var dir string
	var keepDays int
	folder := func() (*Folder, error) {
		if keepDays < 1 {
			return nil, fmt.Errorf("--keep-days is at least 1")
		}
		if dir == "" {
			var err error
			if dir, err = DefaultDir(); err != nil {
				return nil, fmt.Errorf("no folder for the notices (give one with --dir): %w", err)
			}
		}
		return Open(dir, time.Duration(keepDays)*24*time.Hour), nil
	}
	root := &cobra.Command{
		Use:   Command,
		Short: "Keep notices for displays to show, and what was done with them",
		Long: "Keeps notices for displays to show, and what was done with them: when one was shown, clicked, or which of " +
			"its buttons was chosen. It knows nothing of what a notice is about: a click or a button opens its link. Each " +
			"command works on the folder and is done; `mcp` offers the same over an MCP session on stdin and stdout.",
		SilenceUsage: true,
	}
	root.PersistentFlags().StringVar(&dir, "dir", "", "the folder the notices are kept in (default: "+Command+" in the user's config folder)")
	root.PersistentFlags().IntVar(&keepDays, "keep-days", int(DefaultKeep/(24*time.Hour)), "how many days a notice is kept (one that stays is kept until it's answered)")
	root.AddCommand(sendCmd(folder), listCmd(folder), deliveredCmd(folder), choseCmd(folder), statusCmd(folder), mcpCmd(folder))
	return root
}

func sendCmd(folder func() (*Folder, error)) *cobra.Command {
	var n Message
	var buttons []string
	var at string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "send",
		Short: "Send a notice; prints its ID",
		Long:  "Sends a notice: it's kept, and the displays show it. Sending an ID it already has changes nothing.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f, err := folder()
			if err != nil {
				return err
			}
			for _, b := range buttons {
				label, link, ok := strings.Cut(b, "=")
				if !ok {
					return fmt.Errorf("--button is a label and a link: Label=URL, not %q", b)
				}
				n.Buttons = append(n.Buttons, Button{Label: label, Link: link})
			}
			if at != "" {
				if n.At, err = time.Parse(time.RFC3339, at); err != nil {
					return fmt.Errorf("--at: %w", err)
				}
			}
			sent, err := f.Send(n)
			if err != nil {
				return err
			}
			return emit(cmd.OutOrStdout(), asJSON, sent, sent.ID)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&n.Title, "title", "", "short, like a headline (required)")
	fl.StringVar(&n.Body, "body", "", "a sentence or two")
	fl.StringVar(&n.Link, "link", "", "a URL clicking it opens")
	fl.StringArrayVar(&buttons, "button", nil, "a button, as Label=URL (up to 3)")
	fl.BoolVar(&n.Urgent, "urgent", false, "it breaks through focus modes")
	fl.BoolVar(&n.Stays, "stays", false, "it stays on screen, and is kept, until it's clicked or a button is chosen")
	fl.StringArrayVar(&n.Tags, "tag", nil, "a word to find it by (repeatable)")
	fl.StringVar(&n.ID, "id", "", "an ID of your own; sending one it already has changes nothing")
	fl.StringVar(&at, "at", "", "when it happened, if not now (RFC 3339)")
	fl.BoolVar(&asJSON, "json", false, "print the notice as JSON")
	return cmd
}

func listCmd(folder func() (*Folder, error)) *cobra.Command {
	var filter Filter
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List notices, newest first (with --pending, oldest first)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f, err := folder()
			if err != nil {
				return err
			}
			list, err := f.List(filter)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), Listed{Notices: nonNil(list)})
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tAT\tSTATE\tTITLE")
			for _, n := range list {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", n.ID, n.At.Local().Format("Mon Jan 2 15:04"), state(n), n.Title)
			}
			return tw.Flush()
		},
	}
	fl := cmd.Flags()
	fl.BoolVar(&filter.Pending, "pending", false, "only those no display has shown and nobody answered, oldest first")
	fl.StringArrayVar(&filter.IDs, "id", nil, "only this one (repeatable)")
	fl.StringVar(&filter.Tag, "tag", "", "only those with this tag")
	fl.Uint64Var(&filter.Since, "since", 0, "only those changed after this marker")
	fl.IntVar(&filter.Limit, "limit", 0, "at most this many, the first in the order listed (0: all)")
	fl.BoolVar(&asJSON, "json", false, "print them as JSON")
	return cmd
}

func state(n Notice) string {
	switch {
	case n.Answered():
		return "answered"
	case n.Delivered != nil:
		return "shown"
	}
	return "pending"
}

func deliveredCmd(folder func() (*Folder, error)) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "delivered <id>...",
		Short: "Say that a display showed these notices",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, ids []string) error {
			f, err := folder()
			if err != nil {
				return err
			}
			list, err := f.Delivered(ids)
			var lines []string
			for _, n := range list {
				lines = append(lines, n.ID+" shown "+n.Delivered.Local().Format(time.DateTime))
			}
			if printErr := emit(cmd.OutOrStdout(), asJSON, Listed{Notices: nonNil(list)}, strings.Join(lines, "\n")); printErr != nil {
				return printErr
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the notices as JSON")
	return cmd
}

func choseCmd(folder func() (*Folder, error)) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "chose <id> [<button>]",
		Short: "Say that a notice was clicked, or one of its buttons chosen (only the first time is kept)",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := folder()
			if err != nil {
				return err
			}
			button := ""
			if len(args) == 2 {
				button = args[1]
			}
			n, err := f.Chose(args[0], button)
			if err != nil {
				return err
			}
			return emit(cmd.OutOrStdout(), asJSON, n, chosen(n, button))
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the notice as JSON")
	return cmd
}

func chosen(n Notice, button string) string {
	at := n.Clicked
	for _, b := range n.Buttons {
		if b.Label == button && button != "" {
			at = b.Chosen
		}
	}
	what := n.ID + " clicked"
	if button != "" {
		what = n.ID + ": " + button + " chosen"
	}
	return what + " " + at.Local().Format(time.DateTime)
}

func statusCmd(folder func() (*Folder, error)) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Say what's wrong with the notifier, if anything",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f, err := folder()
			if err != nil {
				return err
			}
			h := f.Health()
			lines := []string{"Nothing is wrong."}
			if len(h.Problems) > 0 {
				lines = nil
				for _, p := range h.Problems {
					lines = append(lines, p.Severity+": "+p.What)
				}
			}
			return emit(cmd.OutOrStdout(), asJSON, h, strings.Join(lines, "\n"))
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print it as JSON")
	return cmd
}

func mcpCmd(folder func() (*Folder, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Offer the same as an MCP session on stdin and stdout",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f, err := folder()
			if err != nil {
				return err
			}
			return Server(cmd.Context(), f).Run(cmd.Context(), &sdk.StdioTransport{})
		},
	}
}

func emit(w io.Writer, asJSON bool, v any, text string) error {
	if asJSON {
		return writeJSON(w, v)
	}
	if text == "" {
		return nil
	}
	_, err := fmt.Fprintln(w, text)
	return err
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
