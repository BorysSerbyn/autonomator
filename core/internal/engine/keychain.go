package engine

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type keychain struct {
	kindless
	forgetting atomic.Pointer[[]string]
	forgetter  *Actuator
}

func (g *graph) keychain() *keychain {
	n, _ := known(g, &keychain{})
	return n
}

func (*keychain) Name() string                { return "keychain" }
func (n *keychain) Key() string               { return n.Name() }
func (*keychain) Problems() []problem.Problem { return nil }
func (n *keychain) Below() []statustree.Node  { return brought(n.forgetter) }
func (n *keychain) components() []hookOwner   { return []hookOwner{n.forgetter} }

func (n *keychain) left() []string {
	if keys := n.forgetting.Load(); keys != nil {
		return *keys
	}
	return nil
}

func (n *keychain) saved() any {
	if left := n.left(); len(left) > 0 {
		return left
	}
	return nil
}

func (n *keychain) bring(g *graph) {
	n.forgetter = g.actuator("forget deleted secrets", keeping(n), said.Text{}, func(context.Context, dispatch.Due) error { return n.forgetAll(g.app) })
}

func (n *keychain) restore(s atomicfile.States, key string) error {
	keys, err := atomicfile.Load[[]string](s, key)
	n.forgetting.Store(&keys)
	return err
}

type secretsDropped struct{ Keys []string }

func (c *secretsDropped) apply(g *graph) error {
	n := g.keychain()
	left := slices.Clone(n.left())
	for _, k := range c.Keys {
		if !slices.Contains(left, k) {
			left = append(left, k)
		}
	}
	n.forgetting.Store(&left)
	return nil
}

func (n *keychain) forgetAll(a *App) error {
	var done []string
	var failed error
	for _, k := range n.left() {
		if err := a.Plugins.Secrets.Delete(k); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			failed = errors.Join(failed, err)
			continue
		}
		done = append(done, k)
	}
	if len(done) == 0 {
		return failed
	}
	return errors.Join(failed, a.change(&secretsForgotten{Keys: done}))
}

type secretsForgotten struct{ Keys []string }

func (c *secretsForgotten) apply(g *graph) error {
	n := g.keychain()
	left := slices.DeleteFunc(slices.Clone(n.left()), func(k string) bool { return slices.Contains(c.Keys, k) })
	n.forgetting.Store(&left)
	return nil
}

func (c *secretsForgotten) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.keychain()}
}
