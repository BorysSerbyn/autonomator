package engine

import (
	"cmp"
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *appNode) keepsItsLogShort() {
	path, err := daemonLogFile()
	if path == "" && err == nil {
		return
	}
	looper.Actuator(n, looper.Does("keep the daemon's log short").Noting(fixedBy(said.T("check that "+cmp.Or(path, "it")+" can be written"))), looper.Pace{RetryAfter: time.Hour}, keepsShort(path, err), looper.ChangeToIts(&clockStream{}, theTick))
}

func keepsShort(path string, unknown error) func() looper.Job {
	return func() looper.Job {
		if unknown == nil && !isOver(path, DaemonLogCap) {
			return looper.Job{}
		}
		return looper.Do(func(context.Context) error {
			if unknown != nil {
				return unknown
			}
			return capLog(path)
		})
	}
}
