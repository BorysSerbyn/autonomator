package engine

import (
	"cmp"
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *appNode) keepsItsLogShort(g *graph) {
	path, err := daemonLogFile()
	if path == "" && err == nil {
		return
	}
	g.actuator(n, does("keep the daemon's log short"), said.T("check that "+cmp.Or(path, "it")+" can be written"), pace{retryAfter: time.Hour}, keepsShort(path, err), changeToIts(&clockStream{}, theTick))
}

func keepsShort(path string, unknown error) acting {
	return func(*App) toOutside {
		if unknown == nil && !isOver(path, DaemonLogCap) {
			return toOutside{}
		}
		return doing(func(context.Context) error {
			if unknown != nil {
				return unknown
			}
			return capLog(path)
		})
	}
}
