package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const appKey = "app:"

type appOffer struct {
	key, name    string
	closed, held bool
}

func (o appOffer) missing() bool { return o.closed && !o.held }

func (o appOffer) neededBy(what string) problem.Problem {
	return problem.Problem{What: said.T(what + " needs the app " + o.name + " running, and it isn't"), Fix: said.T(said.Cmd("apps", "open", o.name)), Severity: problem.Error}
}

type runsWithApps interface {
	statustree.Node
	needsRunning(it line) bool
}
