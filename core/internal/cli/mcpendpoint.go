package cli

import (
	"context"
	"errors"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

const callsAnswered = 20 * time.Second

func servingMCP(root *cobra.Command, exe, configPath string) engine.ServeMCP {
	return func(ctx context.Context, servesAt func(url string)) error {
		s := &autonomatorServer{root: root, exe: exe, configPath: configPath, base: ctx}
		path := engine.LayoutOf(configPath).MCPEndpoint()
		saved, _ := mcp.ReadEndpoint(path)
		l, err := mcp.Listen(saved.URL, map[string]*sdk.Server{"": s.build(false), mcp.ReadOnlyPath: s.build(true)})
		if err != nil {
			return outside.NeverStarted(err)
		}
		if err := l.Save(path); err != nil {
			l.Close(0)
			return outside.NeverStarted(err)
		}
		servesAt(l.URL)
		select {
		case <-ctx.Done():
		case <-l.Ended():
		}
		l.Close(callsAnswered)
		return nil
	}
}

func newMCPTokenCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "token <url>",
		Short:       "Print the header that authorizes a client to the daemon's MCP server at <url>, as JSON",
		Hidden:      true,
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := configPath(cmd)
			if err != nil {
				return err
			}
			e, err := mcp.ReadEndpoint(engine.LayoutOf(cfg).MCPEndpoint())
			if err != nil {
				return err
			}
			if args[0] != e.URL {
				return errors.New("the " + product.Command + " daemon's MCP server is at " + e.URL + ", not " + args[0] +
					": `" + product.Command + " mcp connect` registers it again")
			}
			return writeJSON(cmd.OutOrStdout(), map[string]string{"Authorization": e.Authorization()})
		},
	}
}
