package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (a *App) Diagnose(now time.Time, local bool) (*runstatus.Status, error) {
	if err := a.WriteStatus(now); err != nil {
		return nil, err
	}
	s, err := a.RunStatus()
	if err != nil {
		return nil, err
	}
	if local {
		s = s.Own()
	}
	return s, nil
}
