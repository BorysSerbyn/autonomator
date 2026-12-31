package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type jsonValue struct {
	on  *bool
	out any
}

func (v jsonValue) String() string   { return strconv.FormatBool(v.on != nil && *v.on) }
func (v jsonValue) Type() string     { return "bool" }
func (v jsonValue) IsBoolFlag() bool { return true }

func (v jsonValue) Set(s string) error {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return err
	}
	*v.on = b
	return nil
}

func jsonFlag(fs *pflag.FlagSet, out any) *pflag.Flag {
	f := fs.VarPF(jsonValue{on: new(bool), out: out}, "json", "", "machine-readable output")
	f.NoOptDefVal = "true"
	return f
}

func JSONOutputs(root *cobra.Command) map[string]any {
	out := map[string]any{}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Hidden {
			return
		}
		if f := c.Flag("json"); c.Runnable() && f != nil {
			if v, ok := f.Value.(jsonValue); ok {
				out[strings.TrimPrefix(c.CommandPath(), root.Name()+" ")] = v.out
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	return out
}

type ErrorOutput struct {
	Error string `json:"error"`
}

func emit(cmd *cobra.Command, v any, text string) error {
	if wantsJSON(cmd) {
		return writeJSON(cmd.OutOrStdout(), v)
	}
	fmt.Fprintln(cmd.OutOrStdout(), text)
	return nil
}

func reportChecks[T any](cmd *cobra.Command, rows []T, what string, line func(T) (ok bool, text string)) error {
	failed := 0
	var text []string
	for _, r := range rows {
		ok, l := line(r)
		if !ok {
			failed++
		}
		text = append(text, l)
	}
	if err := emit(cmd, rows, strings.Join(text, "\n")); err != nil {
		return err
	}
	if failed > 0 {
		return reported(fmt.Errorf("%d of %d %s have problems", failed, len(rows), what))
	}
	return nil
}

type reportedError struct{ error }

func (e reportedError) Unwrap() error { return e.error }

func reported(err error) error { return reportedError{err} }

func wantsJSON(cmd *cobra.Command) bool {
	if cmd == nil {
		return false
	}
	on, err := cmd.Flags().GetBool("json")
	return err == nil && on
}

func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

var askable = func() bool { return isTerminal(os.Stdin) }

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func oneLine(s string, width int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > width {
		return string([]rune(s)[:width-1]) + "…"
	}
	return s
}

func problemLines(ps []runstatus.Reason) string {
	var b strings.Builder
	for _, p := range ps {
		fmt.Fprintf(&b, "  problem   %s\n", p.Text)
		if p.Fix != "" {
			fmt.Fprintf(&b, "  fix       %s\n", p.Fix)
		}
	}
	return b.String()
}

func problemSaid(p runstatus.Reason) string {
	if p.Fix == "" {
		return p.Text
	}
	return p.Text + "; fix: " + p.Fix
}

func problemsSaid(ps []runstatus.Reason) string {
	said := make([]string, len(ps))
	for i, p := range ps {
		said[i] = p.Text
	}
	return strings.Join(said, "; ")
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func watchFlag(cmd *cobra.Command, v *bool) {
	cmd.Flags().BoolVar(v, "watch", false, "print it again, as one JSON line, each time it changes (until stopped)")
	hideFromTools(cmd, "watch")
}

func eachOnALine(ctx context.Context, w io.Writer) (context.Context, func(any)) {
	ctx, stop := context.WithCancel(ctx)
	var last []byte
	return ctx, func(is any) {
		b, err := json.Marshal(is)
		if err == nil && !bytes.Equal(b, last) {
			_, err = w.Write(append(b, '\n'))
			last = b
		}
		if err != nil {
			stop()
		}
	}
}

func sayOrWhyNot[V, S any](say func(any), shown func(V) S) func(V, error) {
	return func(is V, why error) {
		if why != nil {
			say(ErrorOutput{Error: why.Error()})
		} else {
			say(shown(is))
		}
	}
}
