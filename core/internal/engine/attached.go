package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *automation) attachesAProvider(_ context.Context, a *App, _ tryAgain) (ownChange[*automation], error) {
	def := n.shown()
	if def == nil || def.Prompt == nil {
		return nil, nil
	}
	is := a.attachmentNow()
	if was := n.attached.Load(); was != nil && evaluating.Same(*was, is) {
		return nil, nil
	}
	return func(n *automation) error { return n.attached.holds(is) }, nil
}

func (n *automation) provider() *providerNode {
	if is := n.attached.Load(); is != nil && is.provider != "" {
		return n.g.provider(is.provider)
	}
	return nil
}

func (n *automation) providerWorks(ctx context.Context, def *automationDefinition) error {
	on := n.provider()
	if def.Prompt == nil || on == nil || on.broken() == nil {
		return nil
	}
	_ = n.g.run(ctx, on.asker)
	if err := ctx.Err(); err != nil {
		return err
	}
	if p := on.broken(); p != nil {
		return unmetError{*p, on}
	}
	return nil
}

func (a *App) backendFor(name string) (llm.Backend, error) {
	if _, err := a.settingsRead(); err != nil {
		return nil, err
	}
	is := a.attachmentNow()
	if n := a.graph.automation(name); n != nil && n.attached.Load() != nil {
		is = *n.attached.Load()
	}
	switch {
	case is.why == &llm.NoModel:
		return llm.NewNone(), nil
	case is.why != nil:
		return llm.NotSetUp("", *is.why), nil
	}
	return a.backendNamed(is.provider), nil
}

func (is *attachment) problem(of string) []problem.Problem {
	if is == nil || is.why == nil {
		return nil
	}
	p := problemOf(is.why)
	p.What = said.T(of+": ", p.What)
	return []problem.Problem{*p}
}

func (n *automation) overLimit() string {
	if on := n.provider(); on != nil {
		if read := on.usage.Load(); read != nil && read.Value.Over {
			return read.Value.Reason
		}
	}
	return ""
}
