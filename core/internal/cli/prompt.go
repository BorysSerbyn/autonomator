package cli

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

type prompt struct {
	in  *bufio.Reader
	out io.Writer
}

func newPrompt(cmd *cobra.Command) *prompt {
	return &prompt{in: bufio.NewReader(cmd.InOrStdin()), out: cmd.OutOrStdout()}
}

func (p *prompt) Ask(q string) string {
	fmt.Fprint(p.out, q+" ")
	line, _ := p.in.ReadString('\n')
	return strings.TrimSpace(line)
}

func (p *prompt) Confirm(q string, def bool) bool {
	hint := " [y/N]"
	if def {
		hint = " [Y/n]"
	}
	switch strings.ToLower(p.Ask(q + hint)) {
	case "y", "yes":
		return true
	case "n", "no":
		return false
	}
	return def
}

func (p *prompt) Pick(q string, choices []string) string {
	for {
		answer := p.Ask(q)
		n, err := strconv.Atoi(answer)
		switch {
		case err != nil:
			return answer
		case n >= 1 && n <= len(choices):
			return choices[n-1]
		}
		fmt.Fprintf(p.out, "  %d isn't one of them: a number from 1 to %d, or a name\n", n, len(choices))
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
