package engine

import (
	"errors"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
)

// RemoveAccount removes an account from config, then forgets every
// credential it has (its OAuth tokens and secrets, its app's client
// credentials too): only its own, never its plugin's.
func (a *App) RemoveAccount(name string) error {
	if _, ok := a.Plugins.AccountOf(name); !ok {
		return fmt.Errorf("%s isn't an account", name)
	}
	if _, err := config.RemoveAccount(a.Layout.Config(), name); err != nil {
		return err
	}
	signIns := a.SignIns()
	s, ok := signIns.Find(name)
	if !ok {
		return nil
	}
	if err := signIns.Forget(s, true); err != nil {
		return errors.Join(fmt.Errorf("removed %s, but couldn't forget its credentials", name), err)
	}
	return nil
}
