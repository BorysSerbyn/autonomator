package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type MCPConnectOutput struct {
	Server  string      `json:"server" desc:"Server is its name in them (the app's command)."`
	URL     string      `json:"url" desc:"URL is where they reach it: the MCP server the daemon serves."`
	Already bool        `json:"already,omitempty" desc:"Already is true when every one had it already, and nothing changed."`
	Clients []MCPClient `json:"clients" desc:"Clients are the CLIs it's in: claude-code, codex."`
}

type MCPClient struct {
	Name    string `json:"name" jsonschema:"enum=claude-code,enum=codex"`
	Already bool   `json:"already,omitempty" desc:"Already is true when it had it already."`
}

func newMCPConnectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "connect",
		Short: "Register this app's MCP server with Claude Code and Codex, whichever are installed, for every folder",
		Long: "Registers the MCP server the daemon serves, by its URL (in mcp.json), with Claude Code at user scope " +
			"(`claude mcp add-json`) when it's installed, and with Codex (a table of its own in Codex's config.toml) when it is, " +
			"so their sessions list the app's tools in every folder. Each gets the daemon's token by running `" + product.Command +
			" mcp token`, by a path that survives updates, and may take an hour over a call. Nothing changes where it's " +
			"registered already; any other registration of it, such as an earlier `mcp serve`, is replaced. The daemon does it " +
			"on the claude-code and codex backends, unless mcp.connect is off.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			l, err := layoutOf(cmd)
			if err != nil {
				return err
			}
			want, connected, err := commandsOwn(l).ConnectMCP(cmd.Context())
			if err != nil {
				return err
			}
			out := MCPConnectOutput{Server: product.Command, URL: want.URL, Clients: []MCPClient{}, Already: true}
			var texts []string
			for _, c := range connected {
				out.Clients = append(out.Clients, MCPClient{Name: c.Name, Already: c.Already})
				out.Already = out.Already && c.Already
				texts = append(texts, connectedText(c, want.URL))
			}
			return emit(cmd, out, strings.Join(texts, "\n"))
		},
	}
	jsonFlag(cmd.Flags(), MCPConnectOutput{})
	return cmd
}

func connectedText(c registry.Connected, url string) string {
	if c.Already {
		return c.CLI + " already has " + product.Command + "'s MCP server."
	}
	return "Connected: " + c.CLI + " reaches " + product.Command + "'s MCP server at " + url + " (" + c.Note + ")."
}
