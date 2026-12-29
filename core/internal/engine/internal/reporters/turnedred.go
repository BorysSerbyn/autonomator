package reporters

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type TurnedRed struct {
	Itself, WithIt []string
	already        []string
	atTheStart     bool
}

func (r TurnedRed) Any() bool { return len(r.Itself) > 0 }

func (r TurnedRed) has(key string) bool {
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
	r.atTheStart = was == nil
	for _, n := range is.Nodes {
		switch {
		case !turned[n.Key]:
		case itsOwn[n.Key] || !slices.ContainsFunc(n.Below, func(below string) bool { return turned[below] }):
			r.Itself = append(r.Itself, n.Key)
			if redOnes(n) == 0 {
				r.already = append(r.already, redBelow(n)...)
			}
		default:
			r.WithIt = append(r.WithIt, n.Key)
		}
	}
	slices.Sort(r.already)
	r.already = slices.Compact(r.already)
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
