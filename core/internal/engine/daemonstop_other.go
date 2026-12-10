//go:build !windows

package engine

import "context"

func daemonContext(ctx context.Context, _ *App) (_ context.Context, done func()) {
	return ctx, func() {}
}
