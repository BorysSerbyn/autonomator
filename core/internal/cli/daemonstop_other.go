//go:build !windows

package cli

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func daemonContext(ctx context.Context, _ *engine.App) (_ context.Context, done func()) {
	return ctx, func() {}
}
