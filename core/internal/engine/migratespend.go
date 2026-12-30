package engine

import (
	"errors"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func spendOnItsProvider(a *App, _ secrets.Store) error {
	names, err := providers.Names(a.Layout.Providers())
	if err != nil {
		return leftAsIs(fmt.Errorf("which provider the week's spend was on: %w", err))
	}
	to := slices.IndexFunc(names, func(name string) bool {
		d, err := providers.ReadIn(a.Layout.Providers(), name)
		return err == nil && api.Protocol(d.API.URL) == api.AnthropicProtocol
	})
	if to < 0 {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("which provider the week's spend was on: %w", err))
	}
	spends, left := g.spending().spends(), []error{}
	for _, s := range spends.Kept() {
		if s.Backend == formerAPI {
			s.Backend = names[to]
			left = append(left, leftAsIs(spends.Change(s)))
		}
	}
	return errors.Join(left...)
}
