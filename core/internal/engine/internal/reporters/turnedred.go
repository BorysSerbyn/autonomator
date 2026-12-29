package reporters

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type TurnedRed struct {
	Itself, WithIt, RedAlready []string
	AtTheStart                 bool
}

func (r TurnedRed) Any() bool { return len(r.Itself) > 0 }

func (r TurnedRed) Has(key string) bool {
	return slices.Contains(r.Itself, key) || slices.Contains(r.WithIt, key)
}

func WhatTurnedRed(was, is *runstatus.Snapshot) (r TurnedRed) {
	if !slices.ContainsFunc(is.Nodes, isRed) {
		return r
	}
	before, turned, itsOwn := nodesOf(was), map[string]bool{}, map[string]bool{}
	for _, n := range is.Nodes {
		if !isRed(n) {
			continue
		}
		old := before[n.Key]
		itsOwn[n.Key] = redOnes(n) > redOnes(old)
		turned[n.Key] = itsOwn[n.Key] || !isRed(old)
	}
	r.AtTheStart = was == nil
	for _, n := range is.Nodes {
		switch {
		case !turned[n.Key]:
		case itsOwn[n.Key] || !slices.ContainsFunc(n.Below, func(below string) bool { return turned[below] }):
			r.Itself = append(r.Itself, n.Key)
			if redOnes(n) == 0 {
				r.RedAlready = append(r.RedAlready, redBelow(n)...)
			}
		default:
			r.WithIt = append(r.WithIt, n.Key)
		}
	}
	slices.Sort(r.RedAlready)
	r.RedAlready = slices.Compact(r.RedAlready)
	return r
}

func isRed(n runstatus.Node) bool { return n.Status.Health == runstatus.HealthError }

func redOnes(n runstatus.Node) (red int) {
	for _, p := range n.Problems {
		if p.Health == runstatus.HealthError {
			red++
		}
	}
	return red
}

func redBelow(n runstatus.Node) (red []string) {
	for _, p := range n.ProblemsBelow {
		if p.Health == runstatus.HealthError {
			red = append(red, p.Node)
		}
	}
	return red
}

func nodesOf(s *runstatus.Snapshot) map[string]runstatus.Node {
	nodes := map[string]runstatus.Node{}
	if s != nil {
		for _, n := range s.Nodes {
			nodes[n.Key] = n
		}
	}
	return nodes
}

func Settled(r TurnedRed, notices []Notice) string {
	var told, none []string
	about := map[string]bool{}
	for _, n := range notices {
		about[n.About] = true
		if n.Red {
			told = append(told, n.About+" is red")
		} else {
			told = append(told, n.About+" recovered")
		}
	}
	for _, key := range r.Itself {
		if !about[key] {
			none = append(none, key)
		}
	}
	if len(none) > 0 {
		told = append(told, "none about "+strings.Join(none, ", "))
	}
	if len(told) == 0 {
		return ""
	}
	return "notifications: " + strings.Join(told, "; ")
}
