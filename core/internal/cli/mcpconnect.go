package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type MCPConnectOutput struct {
	Server  string      `json:"server" desc:"Server is its name in them (the app's command)."`
	Command []string    `json:"command" desc:"Command is what they run to start it."`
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
		Long: "Runs `claude mcp add --scope user " + product.Command + " -- <" + product.Command + "> mcp serve` when Claude " +
			"Code is installed, and `codex mcp add " + product.Command + " -- <" + product.Command + "> mcp serve` when Codex " +
			"is, so their sessions list the app's tools in every folder, by a path that survives updates. Nothing " +
			"changes where it's registered already; one whose command is gone is replaced. Setup does it on the " +
			"claude-code and codex backends.",
		Annotations: map[string]string{annNotReadOnly: "it changes Claude Code's and Codex's own config"},
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			command, err := llm.MCPServeCommand()
			if err != nil {
				return err
			}
			app, err := loadApp(cmd)
			if err != nil {
				return err
			}
			connected, err := registry.ConnectMCP(cmd.Context(), app.LLMEnv(), command)
			if err != nil {
				return err
			}
			out := MCPConnectOutput{Server: product.Command, Command: command, Clients: []MCPClient{}, Already: true}
			var texts []string
			for _, c := range connected {
				out.Clients = append(out.Clients, MCPClient{Name: c.Name, Already: c.Already})
				out.Already = out.Already && c.Already
				texts = append(texts, connectedText(c, command))
			}
			return emit(cmd, out, strings.Join(texts, "\n"))
		},
	}
	jsonFlag(cmd.Flags(), MCPConnectOutput{})
	return cmd
}

func connectedText(c registry.Connected, command []string) string {
	if c.Already {
		return c.CLI + " already has " + product.Command + "'s MCP server."
	}
	return "Connected: " + c.CLI + " runs `" + strings.Join(command, " ") + "` for its " + product.Command + " MCP server (" + c.Note + ")."
}
