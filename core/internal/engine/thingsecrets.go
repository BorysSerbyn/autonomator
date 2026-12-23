package engine

import (
	"errors"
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
