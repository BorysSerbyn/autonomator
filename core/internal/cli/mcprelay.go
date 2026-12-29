package cli

import (
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newMCPServeCmd() *cobra.Command {
	var readOnlyMode bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Relay an MCP client over stdio to the tools the daemon serves",
		Long: "For MCP clients that start a server over stdio (Claude Desktop, or one set up by hand): it passes the client's " +
			"messages to the daemon's MCP server, whose tools are the commands used most: reading status, " + edge.Tree + " and runs, " +
			"the guide, and adding, changing, running and deleting " + edge.Nouns + ". Everything else is the CLI. " +
			"While the daemon isn't running it answers on its own, saying so, and offers the tools once it runs. " +
			"--read-only relays only the read-only tools.",
		Example:     "  Claude Desktop, in claude_desktop_config.json:\n    {\"mcpServers\": {\"" + product.Command + "\": {\"command\": \"" + product.Command + "\", \"args\": [\"mcp\", \"serve\"]}}}",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := configPath(cmd)
			if err != nil {
				return err
			}
			r := &mcp.Relay{Endpoint: engine.LayoutOf(cfg).MCPEndpoint(), Down: daemonDown, Instructions: mcpInstructions}
			if readOnlyMode {
				r.Path = mcp.ReadOnlyPath
			}
			err = r.Run(cmd.Context(), &sdk.StdioTransport{})
			if cmd.Context().Err() != nil {
				return nil
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&readOnlyMode, "read-only", false, "relay only read-only tools")
	return cmd
}

var daemonDown = "The " + product.Command + " daemon isn't running, so its tools can't be used: start it with `" +
	product.Command + " login-items start`. Its tools appear once it runs."
