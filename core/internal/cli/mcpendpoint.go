package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

const callsDrained = 20 * time.Second

func servingMCP(s *autonomatorServer) engine.Beside {
	return func(ctx context.Context) (func(), error) {
		path := engine.LayoutOf(s.configPath).MCPEndpoint()
		saved, _ := mcp.ReadEndpoint(path)
		s.base = ctx
		l, err := mcp.Listen(saved, map[string]*sdk.Server{"": s.build(false), mcp.ReadOnlyPath: s.build(true)})
		if err != nil {
			return nil, fmt.Errorf("serving MCP: %w", err)
		}
		if err := l.Save(path); err != nil {
			l.Close(nil)
			return nil, fmt.Errorf("serving MCP: %w", err)
		}
		done := make(chan struct{})
		go func() {
			<-ctx.Done()
			l.Close(func() { s.drain(callsDrained) })
			close(done)
		}()
		return func() { <-done }, nil
	}
}

func newMCPTokenCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "token",
		Short:       "Print the header that authorizes a client to the daemon's MCP server, as JSON",
		Hidden:      true,
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := configPath(cmd)
			if err != nil {
				return err
			}
			e, err := mcp.ReadEndpoint(engine.LayoutOf(cfg).MCPEndpoint())
			if errors.Is(err, fs.ErrNotExist) {
				return errors.New("the " + product.Command + " daemon has never served MCP: start it with `" + product.Command + " login-items start`")
			}
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), map[string]string{"Authorization": e.Authorization()})
		},
	}
}
