package engine

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerKeychainKey = "keychain"

func noStateFile(a *App, s secrets.Store) error {
	l := a.Layout
	forgotten := a.moveOut(formerKeychainKey, func(raw json.RawMessage) error {
		var keys []string
		if err := json.Unmarshal(raw, &keys); err != nil {
			return err
		}
		return deleteSecrets(s, slices.DeleteFunc(keys, func(key string) bool {
			_, rest, _ := strings.Cut(key, "/")
			name, _, _ := strings.Cut(rest, "/")
			return l.storeHaving(name) != nil
		}))
	})
	states, err := l.readFormerState()
	if err != nil {
		return leftAsIs(err)
	}
	maps.DeleteFunc(states, func(key string, raw json.RawMessage) bool {
		waits := l.isAThing(key) || strings.HasPrefix(key, streamKey) && hasRead(raw) ||
			slices.Contains([]string{formerCoreKey, formerNotifyingKey, formerToldKey, formerClockKey, formerKeychainKey}, key)
		return !waits
	})
	left := []error{forgotten, leftAsIs(l.writeFormerState(states))}
	for _, former := range []string{l.formerNotifications(), l.formerStreamState(), l.formerTrust(), l.formerUnmet()} {
		left = append(left, leftAsIs(removeIfThere(former+".lock")))
	}
	return errors.Join(left...)
}
