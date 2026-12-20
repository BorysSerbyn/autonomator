package cli

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	annReadOnly     = "autono/read-only"
	annReadOnlyWith = "autono/read-only-with"
	annTool         = "autono/mcp-tool"
)

func readOnly() map[string]string { return map[string]string{annReadOnly: "true"} }

func mcpTool(c *cobra.Command) *cobra.Command { return annotate(c, annTool, "true") }

func isTool(c *cobra.Command) bool { return c.Annotations[annTool] != "" }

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
	annNotForTools = "autono/not-for-tools"
	annMCPValues   = "autono/mcp-values"
	annNotForMCP   = "autono/not-for-mcp"
	annLasting     = "autono/lasting"
	annServed      = "autono/served"
	annServedRO    = "autono/served-read-only"
	annServedArgs  = "autono/served-args"
	annFileOut     = "autono/file-out"
)

func annotate(c *cobra.Command, key, value string) *cobra.Command {
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[key] = value
	return c
}

func hideFromTools(c *cobra.Command, flag string) {
	_ = c.Flags().SetAnnotation(flag, annNotForTools, []string{"true"})
}

func hiddenFromTools(f *pflag.Flag) bool { return len(f.Annotations[annNotForTools]) > 0 }

func offerToMCP(c *cobra.Command, flag string, values ...string) {
	_ = c.Flags().SetAnnotation(flag, annMCPValues, values)
}

func keepFromMCP(c *cobra.Command, flag string) {
	_ = c.Flags().SetAnnotation(flag, annNotForMCP, []string{"true"})
}

func keptFromMCP(f *pflag.Flag) bool { return len(f.Annotations[annNotForMCP]) > 0 }

const (
	annViaStdin = "autono/via-stdin"
	annRedact   = "autono/redact"
)

func served(c *cobra.Command, readOnlyToo bool, only ...string) *cobra.Command {
	if len(only) > 0 {
		annotate(c, annServedArgs, strings.Join(only, " "))
	}
	if readOnlyToo {
		return annotate(c, annServedRO, "true")
	}
	return annotate(c, annServed, "true")
}

func lasting(c *cobra.Command) *cobra.Command { return annotate(c, annLasting, "true") }
