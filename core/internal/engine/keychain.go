package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type keychain struct {
	kindless
	keeper *Actuator
}

func (g *graph) keychain() *keychain {
	n, _ := known(g, &keychain{})
	return n
}

func (*keychain) Name() string                { return "keychain" }
func (n *keychain) Key() string               { return n.Name() }
func (*keychain) Verdict() statustree.Verdict { return statustree.Verdict{} }
func (n *keychain) Below() []statustree.Node  { return brought(n.keeper) }
func (n *keychain) components() []hookOwner   { return []hookOwner{n.keeper} }

const keepingTheKeychain = "keep the keychain in line"

const secretsRetry = 5 * time.Minute

func (n *keychain) bring(g *graph) {
	n.keeper = g.actuator(keepingTheKeychain, changeTo(n), said.Text{}, func(_ context.Context, d dispatch.Due) error {
		err := n.keepInLine(g)
		if err != nil {
			d.Again(secretsRetry)
		}
		return err
	})
}

type keptSecret struct {
	key  string
	made func() string
}

var keychainHolds []func(g *graph) []keptSecret

func (*keychain) keepInLine(g *graph) error {
	var failed error
	for _, holds := range keychainHolds {
		for _, k := range holds(g) {
			failed = errors.Join(failed, g.app.Plugins.Secrets.Set(k.key, k.made()))
		}
	}
	return failed
}

func deleteSecrets(store secrets.Store, keys []string) error {
	var failed error
	for _, key := range keys {
		failed = errors.Join(failed, store.Delete(key))
	}
	return failed
}

type keepsSecrets interface{ ownSecrets() []string }

func secretKeysOf(o UserDefined) (keys []string) {
	if own, ok := o.(keepsSecrets); ok {
		keys = own.ownSecrets()
	}
	var declared []string
	if x := o.defined(); x != nil {
		for _, sec := range x.secrets() {
			declared = append(declared, sec.Name)
		}
	}
	if rec := o.installed().trusted.Load(); rec != nil {
		declared = append(declared, rec.Secrets()...)
	}
	for _, sec := range declared {
		if key := SecretKey(o.installed().store.secretPrefix(), o.Name(), sec); !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}
