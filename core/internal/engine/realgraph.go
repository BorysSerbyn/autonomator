package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
)

type kindOfThing struct {
	prefix  string
	named   func(name string) thing
	comesTo string
	folder  func(Layout) string
	state   string
}

func whatComesTo(kind string) (prefixes []string) {
	for _, k := range kindsOfThings {
		if k.comesTo == kind {
			prefixes = append(prefixes, k.prefix)
		}
	}
	return prefixes
}

var kindsOfThings []kindOfThing

func (g *graph) made(name string, saidByTheAppAlone bool) (how string, makes func(looper.Write) looper.Thing) {
	is, of := g.theApp().partNamed(name), kindNamed(name)
	if is != nil && (of == nil || saidByTheAppAlone) {
		return "with the app", g.making(is.made)
	}
	return "from a file", g.making(of)
}

func (g *graph) making(of func() thing) func(looper.Write) looper.Thing {
	if of == nil {
		return nil
	}
	return func(w looper.Write) looper.Thing {
		x := of()
		g.join(w, x)
		return x
	}
}

func (n *appNode) partNamed(name string) *part {
	if i := slices.IndexFunc(n.boot, func(p part) bool { return p.name == name }); i >= 0 {
		return &n.boot[i]
	}
	return nil
}

func kindNamed(key string) func() thing {
	for _, k := range kindsOfThings {
		if name, is := strings.CutPrefix(key, k.prefix); is {
			return func() thing { return k.named(name) }
		}
	}
	return nil
}

func alongWhatExists[N statustree.Node, V any](g *graph, of func(N) evaluating.Input[V]) evaluating.Input[[]V] {
	return evaluating.Each(g.WhatExists(), func(all []looper.Thing) (each []evaluating.Input[V]) {
		for _, n := range all {
			if x, is := n.(N); is {
				each = append(each, of(x))
			}
		}
		return each
	})
}
