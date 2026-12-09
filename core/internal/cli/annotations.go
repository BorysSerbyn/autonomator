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

const annNotForMCP = "autono/not-for-mcp"

func hideFromMCP(c *cobra.Command, flag string) {
	_ = c.Flags().SetAnnotation(flag, annNotForMCP, []string{"true"})
}

func hiddenFromMCP(f *pflag.Flag) bool { return len(f.Annotations[annNotForMCP]) > 0 }

const (
	annViaStdin = "autono/via-stdin"
	annRedact   = "autono/redact"
)
