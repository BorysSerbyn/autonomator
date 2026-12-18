package cli

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	annReadOnly     = "autono/read-only"
	annReadOnlyWith = "autono/read-only-with"
	annNotReadOnly  = "autono/not-read-only"
)

func readOnly() map[string]string { return map[string]string{annReadOnly: "true"} }

func isReadOnly(c *cobra.Command) bool { return c.Annotations[annReadOnly] == "true" }

func ranReadOnly(c *cobra.Command) bool {
	if isReadOnly(c) {
		return true
	}
	flag := c.Annotations[annReadOnlyWith]
	on, _ := c.Flags().GetBool(flag)
	return flag != "" && on
}

const (
	annNotForMCP    = "autono/not-for-mcp"
	annNotForAgents = "autono/not-for-agents"
	annNoTool       = "autono/no-tool"
	annLasting      = "autono/lasting"
	annSignsIn      = "autono/signs-in"
	annPlainText    = "autono/plain-text"
	annAfterTool    = "autono/after-tool"
	annServed       = "autono/served"
	annServedRO     = "autono/served-read-only"
	annFileOut      = "autono/file-out"
)

func annotate(c *cobra.Command, key, value string) *cobra.Command {
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[key] = value
	return c
}

func notATool(c *cobra.Command, why string) *cobra.Command { return annotate(c, annNoTool, why) }

func hideFromMCP(c *cobra.Command, flag string) {
	_ = c.Flags().SetAnnotation(flag, annNotForMCP, []string{"true"})
}

func hiddenFromMCP(f *pflag.Flag) bool { return len(f.Annotations[annNotForMCP]) > 0 }

func keepFromAgents(c *cobra.Command, flag string) {
	_ = c.Flags().SetAnnotation(flag, annNotForAgents, []string{"true"})
}

func keptFromAgents(f *pflag.Flag) bool { return len(f.Annotations[annNotForAgents]) > 0 }

const (
	annViaStdin = "autono/via-stdin"
	annRedact   = "autono/redact"
)

func served(c *cobra.Command, readOnlyToo bool) *cobra.Command {
	if readOnlyToo {
		return annotate(c, annServedRO, "true")
	}
	return annotate(c, annServed, "true")
}

func lasting(c *cobra.Command) *cobra.Command {
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[annLasting] = "true"
	return c
}
