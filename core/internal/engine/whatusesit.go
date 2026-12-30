package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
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

func (n *providerNode) isUsedBy(look *evaluating.Look, x usesProviders) bool {
	return x.hasLine(line{n, false}) && x.isOn(look)
}

func (n *providerNode) usedNow() pointers[string] {
	by, look := pointers[string]{}, &evaluating.Look{}
	for x := range installed[usesProviders](n.g) {
		if n.isUsedBy(look, x) {
			by = append(by, x.Name())
		}
	}
	slices.Sort(by)
	return by
}

func (n *providerNode) mayBeUsedAnew(part string) bool {
	x := n.g.exists.At(part)
	if by, uses := x.(usesProviders); uses {
		return n.isUsedBy(&evaluating.Look{}, by) != slices.Contains(n.usedBy.Load().each(), by.Name())
	}
	_, installs := x.(definedByFile)
	return installs && anyOf(installed[usesProviders](n.g), func(by usesProviders) bool {
		return by.hasLine(line{n, false}) && reliesOn(by, part)
	})
}

func (n *providerNode) heedsWhatUsesIt(context.Context, *App, tryAgain) (ownChange[*providerNode], error) {
	is := n.usedNow()
	if was := n.usedBy.Load(); was != nil && was.Same(is) {
		return nil, nil
	}
	return func(n *providerNode) error { return n.usedBy.holds(is) }, nil
}
