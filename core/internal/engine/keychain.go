package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"time"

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
	keeper     *Actuator
}

func (g *graph) keychain() *keychain {
	n, _ := known(g, &keychain{})
	return n
}

func (*keychain) Name() string                { return "keychain" }
func (n *keychain) Key() string               { return n.Name() }
func (*keychain) Problems() []problem.Problem { return nil }
func (n *keychain) Below() []statustree.Node  { return brought(n.keeper) }
func (n *keychain) components() []hookOwner   { return []hookOwner{n.keeper} }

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
	n.keeper = g.actuator(keepingTheKeychain, changeTo(n), said.Text{}, func(_ context.Context, d dispatch.Due) error {
		err := n.keepInLine(g)
		if err != nil {
			d.Again(secretsRetry)
		}
		return err
	})
}

func (n *keychain) restore(s atomicfile.States, key string) error {
	keys, err := atomicfile.Load[[]string](s, key)
	n.forgetting.Store(&keys)
	return err
}

type secretsDropped struct{ Keys []string }

func (*secretsDropped) changed(g *graph) []statustree.Node { return []statustree.Node{g.keychain()} }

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

const keepingTheKeychain = "keep the keychain in line"

var secretsRetry = 5 * time.Minute

type keptSecret struct {
	key  string
	made func() string
}

var keychainHolds []func(g *graph) []keptSecret

func (n *keychain) keepInLine(g *graph) error {
	store := g.app.Plugins.Secrets
	var failed error
	for _, holds := range keychainHolds {
		for _, k := range holds(g) {
			failed = errors.Join(failed, store.Set(k.key, k.made()))
		}
	}
	for _, k := range n.left() {
		if err := store.Delete(k); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

type secretsClaimed struct{ Names []string }

func (*secretsClaimed) changed(g *graph) []statustree.Node { return []statustree.Node{g.keychain()} }

func (c *secretsClaimed) apply(g *graph) error {
	n := g.keychain()
	left := slices.DeleteFunc(slices.Clone(n.left()), func(k string) bool {
		_, rest, _ := strings.Cut(k, "/")
		return slices.ContainsFunc(c.Names, func(name string) bool { return rest == name || strings.HasPrefix(rest, name+"/") })
	})
	if len(left) != len(n.left()) {
		n.forgetting.Store(&left)
	}
	return nil
}
