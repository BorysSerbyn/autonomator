package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const requestSettle = 3 * time.Second

func (d *daemon) permissionRequest(ctx context.Context, name string) (PermissionRequestFacts, error) {
	if !permissions.Known(name) {
		return PermissionRequestFacts{}, fmt.Errorf("unknown permission %q (one of: %s)", name, strings.Join(permissions.Names(), ", "))
	}
	ok, why := canRequestPermission(name)
	p, asked := d.live.permission(name), time.Now()
	if err := d.live.loop.apply(&permissionRequested{Name: name, At: asked}); err != nil {
		return PermissionRequestFacts{}, err
	}
	if err := d.pl.runNowAndWait(ctx, p.asker.hook); err != nil {
		return PermissionRequestFacts{}, err
	}
	if err := d.live.loop.apply(&permissionAsked{Name: name, For: asked, At: time.Now()}); err != nil {
		return PermissionRequestFacts{}, err
	}
	settle, cancel := context.WithTimeout(ctx, requestSettle)
	defer cancel()
	d.judged.until(settle, func() bool {
		r := p.request.Load()
		return r != nil && !r.at.Before(asked) && r.answered(p)
	})
	if err := ctx.Err(); err != nil {
		return PermissionRequestFacts{}, err
	}
	out := PermissionRequestFacts{PermissionFacts: p.view(d.live.dependents()), Asked: ok}
	if !ok {
		out.Why = said.T(why)
	}
	out.instruct()
	return out, nil
}
