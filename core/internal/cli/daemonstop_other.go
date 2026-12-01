//go:build !windows

package cli

import (
	"context"

	"github.com/BorysSerbyn/process-automator/core/internal/engine"
)

// daemonContext: the daemon is stopped by signals here (its service
// manager's), which ctx already ends on.
func daemonContext(ctx context.Context, _ *engine.App) (_ context.Context, done func()) {
	return ctx, func() {}
}
