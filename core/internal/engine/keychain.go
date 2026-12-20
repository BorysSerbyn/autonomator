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
	n.forgetter = g.actuator(forgettingSecrets, keeping(n), said.Text{}, func(_ context.Context, d dispatch.Due) error {
		err := n.forgetAll(g.app)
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

const forgettingSecrets = "forget deleted secrets"

var secretsRetry = 5 * time.Minute

func (n *keychain) forgetAll(a *App) error {
	var failed error
	for _, k := range n.left() {
		if err := a.Plugins.Secrets.Delete(k); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

type secretsClaimed struct{ Name string }

func (c *secretsClaimed) apply(g *graph) error {
	n := g.keychain()
	left := slices.DeleteFunc(slices.Clone(n.left()), func(k string) bool {
		_, rest, _ := strings.Cut(k, "/")
		return rest == c.Name || strings.HasPrefix(rest, c.Name+"/")
	})
	n.forgetting.Store(&left)
	return nil
}

func (g *graph) runHere(_ context.Context, hook string) error {
	if hook == forgettingSecrets {
		return g.keychain().forgetAll(g.app)
	}
	return nil
}
