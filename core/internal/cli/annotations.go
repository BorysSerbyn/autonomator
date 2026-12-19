package cli

import (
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
	annNotForMCP   = "autono/not-for-mcp"
	annMCPValues   = "autono/mcp-values"
	annNotForTools = "autono/not-for-tools"
	annLasting     = "autono/lasting"
	annServed      = "autono/served"
	annServedRO    = "autono/served-read-only"
	annFileOut     = "autono/file-out"
)

func annotate(c *cobra.Command, key, value string) *cobra.Command {
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[key] = value
	return c
}

func hideFromMCP(c *cobra.Command, flag string) {
	_ = c.Flags().SetAnnotation(flag, annNotForMCP, []string{"true"})
}

func hiddenFromMCP(f *pflag.Flag) bool { return len(f.Annotations[annNotForMCP]) > 0 }

func offerToMCP(c *cobra.Command, flag string, values ...string) {
	_ = c.Flags().SetAnnotation(flag, annMCPValues, values)
}

func keepFromTools(c *cobra.Command, flag string) {
	_ = c.Flags().SetAnnotation(flag, annNotForTools, []string{"true"})
}

func keptFromTools(f *pflag.Flag) bool { return len(f.Annotations[annNotForTools]) > 0 }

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

func lasting(c *cobra.Command) *cobra.Command { return annotate(c, annLasting, "true") }
