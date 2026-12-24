package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (d *daemon) permissionRequest(ctx context.Context, name string) (PermissionRequestFacts, error) {
	if !permissions.Known(name) {
		return PermissionRequestFacts{}, fmt.Errorf("unknown permission %q (one of: %s)", name, strings.Join(permissions.Names(), ", "))
	}
	ok, why := canRequestPermission(name)
	if err := d.live.loop.applyThenRun(ctx, &permissionRequested{Name: name, At: time.Now()}); err != nil {
		return PermissionRequestFacts{}, err
	}
	if err := d.pl.runNowAndWait(ctx, d.live.permissionSystem().checker); err != nil {
		return PermissionRequestFacts{}, err
	}
	p := d.live.permission(name)
	if err := d.pl.runNowAndWait(ctx, d.live.answersToTake()...); err != nil {
		return PermissionRequestFacts{}, err
	}
	out := PermissionRequestFacts{PermissionFacts: p.view(d.live.dependents()), Asked: ok}
	if !ok {
		out.Why = said.T(why)
	}
	out.instruct()
	return out, nil
}
