package engine

import (
	"errors"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func deleteSecrets(store secrets.Store, keys []string) error {
	var failed error
	for _, key := range keys {
		failed = errors.Join(failed, store.Delete(key))
	}
	return failed
}

func takeOutSecrets(store secrets.Store, keys []string) (putBack func() error, err error) {
	taken := map[string]string{}
	putBack = func() error {
		var failed error
		for key, value := range taken {
			if err := store.Set(key, value); err != nil {
				failed = errors.Join(failed, fmt.Errorf("the secret %s is gone, as it couldn't be put back: %w", key, err))
			}
		}
		return failed
	}
	for _, key := range keys {
		value, stored, err := secrets.Lookup(store, key)
		if err == nil {
			err = store.Delete(key)
		}
		if err != nil {
			return nil, errors.Join(err, putBack())
		}
		if stored {
			taken[key] = value
		}
	}
	return putBack, nil
}

type keepsSecrets interface{ ownSecrets() []string }

func secretKeysOf(of definedByFile) (keys []string) {
	if own, ok := of.(keepsSecrets); ok {
		keys = own.ownSecrets()
	}
	o, trusted := of.(needsTrust)
	if !trusted {
		return keys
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
		if key := SecretKey(o.kind().secretPrefix(), o.Name(), sec); !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}
