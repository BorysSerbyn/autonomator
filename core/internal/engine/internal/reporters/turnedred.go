package reporters

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type TurnedRed struct {
	Key                string
	JudgedAt           string
	WithIt, RedAlready []string
}

func (r TurnedRed) Has(key string) bool { return r.Key == key || slices.Contains(r.WithIt, key) }

func WhatTurnedRed(was, is *runstatus.Snapshot, judgedHere func(key string) bool) (each []TurnedRed) {
	if !slices.ContainsFunc(is.Nodes, isRed) {
		return nil
	}
	before, above := nodesOf(was), map[string][]string{}
	turned, itsOwn := map[string]bool{}, map[string]bool{}
	for _, n := range is.Nodes {
		old := before[n.Key]
		itsOwn[n.Key] = isRed(n) && anyNew(redOnes(n), redOnes(old))
		turned[n.Key] = itsOwn[n.Key] || isRed(n) && !isRed(old)
		for _, below := range n.Below {
			above[below] = append(above[below], n.Key)
		}
	}
	for _, n := range is.Nodes {
		itsOwn[n.Key] = itsOwn[n.Key] || turned[n.Key] && !slices.ContainsFunc(n.Below, func(below string) bool { return turned[below] })
	}
	for _, n := range is.Nodes {
		if !itsOwn[n.Key] {
			continue
		}
		r := TurnedRed{Key: n.Key}
		if len(redOnes(n)) == 0 {
			r.RedAlready = redBelow(n)
		}
		withIt := upFrom(n.Key, above, func(key string) bool { return turned[key] })
		for _, m := range is.Nodes {
			if slices.Contains(withIt, m.Key) && !itsOwn[m.Key] {
				r.WithIt = append(r.WithIt, m.Key)
			}
		}
		for _, key := range upFrom(n.Key, above, func(string) bool { return true }) {
			if judgedHere(key) {
				r.JudgedAt = key
				break
			}
		}
		each = append(each, r)
	}
	return each
}

func upFrom(key string, above map[string][]string, goesOn func(key string) bool) (up []string) {
	up = []string{key}
	for at := 0; at < len(up); at++ {
		for _, k := range above[up[at]] {
			if goesOn(k) && !slices.Contains(up, k) {
				up = append(up, k)
			}
		}
	}
	return up
}

func isRed(n runstatus.Node) bool { return n.Status.Health == runstatus.HealthError }

func redOnes(n runstatus.Node) (red []string) {
	for _, p := range n.Problems {
		if p.Health == runstatus.HealthError {
			red = append(red, withoutWhatVaries(p.Text))
		}
	}
	return red
}

func anyNew(red, old []string) bool {
	return slices.ContainsFunc(red, func(p string) bool {
		at := slices.Index(old, p)
		if at < 0 {
			return true
		}
		old = slices.Delete(old, at, at+1)
		return false
	})
}

func withoutWhatVaries(problem string) string {
	said := problem
	for piece := range strings.SplitSeq(problem, ": ") {
		if strings.Contains(piece, " ") {
			said = piece
			break
		}
	}
	return strings.Map(func(r rune) rune {
		if '0' <= r && r <= '9' {
			return -1
		}
		return r
	}, said)
}

func redBelow(n runstatus.Node) (red []string) {
	for _, p := range n.ProblemsBelow {
		if p.Health == runstatus.HealthError && !slices.Contains(red, p.Node) {
			red = append(red, p.Node)
		}
	}
	return red
}

func nodesOf(s *runstatus.Snapshot) map[string]runstatus.Node {
	if s == nil {
		return nil
	}
	nodes := make(map[string]runstatus.Node, len(s.Nodes))
	for _, n := range s.Nodes {
		nodes[n.Key] = n
	}
	return nodes
}
