package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type usesProviders interface {
	thing
	hasLine(l line) bool
	isOn(look *evaluating.Look) bool
	modelsOn(provider string) []string
}

func (n *providerNode) modelsAskedOfIt(def *providerDefinition) (names []string) {
	if def.API.Model != "" {
		names = append(names, def.API.Model)
	}
	for x := range installed[usesProviders](n.g) {
		for _, model := range x.modelsOn(n.name) {
			if model != "" && !slices.Contains(names, model) {
				names = append(names, model)
			}
		}
	}
	return names
}

func (n *providerNode) mayBeUsedBy() (by []statustree.Node) {
	for x := range installed[usesProviders](n.g) {
		if x.hasLine(line{n, false}) {
			by = append(by, x)
		}
	}
	return by
}

func (n *providerNode) usedNow() pointers[string] {
	by, look := pointers[string]{}, &evaluating.Look{}
	for _, x := range n.mayBeUsedBy() {
		if x.(usesProviders).isOn(look) {
			by = append(by, x.Name())
		}
	}
	slices.Sort(by)
	return by
}

func (n *providerNode) heedsWhatUsesIt(context.Context, *App, tryAgain) (ownChange[*providerNode], error) {
	is := n.usedNow()
	if was := n.usedBy.Load(); was != nil && was.Same(is) {
		return nil, nil
	}
	return func(n *providerNode) error { return n.usedBy.holds(is) }, nil
}
