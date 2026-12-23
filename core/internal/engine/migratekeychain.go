package engine

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerKeychainKey = "keychain"

func noSecretsLeftToForget(a *App, s secrets.Store) error {
	return a.convertSaved(func(g *graph) error {
		return g.moveOut(formerKeychainKey, func(raw json.RawMessage) error {
			var left []string
			if err := json.Unmarshal(raw, &left); err != nil {
				return err
			}
			return deleteSecrets(s, slices.DeleteFunc(left, func(key string) bool {
				_, rest, _ := strings.Cut(key, "/")
				name, _, _ := strings.Cut(rest, "/")
				return a.Layout.storeHaving(name) != nil
			}))
		})
	})
}
