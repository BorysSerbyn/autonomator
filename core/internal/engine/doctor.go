package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (a *App) Diagnose(ctx context.Context, local bool) (*runstatus.Status, error) {
	s, err := a.ask(ctx, askDoctor, nil)
	if err == nil && local {
		s = s.Own()
	}
	return s, err
}
