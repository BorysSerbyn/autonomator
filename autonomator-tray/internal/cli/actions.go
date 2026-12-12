package cli

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func Find(actions []contract.Action, name string) (contract.Action, bool) {
	i := slices.IndexFunc(actions, func(a contract.Action) bool { return a.Name == name })
	if i < 0 {
		return contract.Action{}, false
	}
	return actions[i], true
}

func Can(actions []contract.Action, name string) bool {
	_, ok := Find(actions, name)
	return ok
}

func (c CLI) Act(out any, actions []contract.Action, name string, extra ...string) error {
	return c.act(Timeout, out, actions, name, extra)
}

func (c CLI) Await(out any, actions []contract.Action, name string, extra ...string) error {
	return c.act(0, out, actions, name, extra)
}

func (c CLI) act(limit time.Duration, out any, actions []contract.Action, name string, extra []string) error {
	a, ok := Find(actions, name)
	if !ok {
		return &Failure{Message: name + " isn't offered now"}
	}
	if out == nil {
		out = new(any)
	}
	return c.callWithin(limit, out, append(slices.Clone(a.Command), extra...)...)
}

func (c CLI) SignInWith(actions []contract.Action) error {
	a, ok := Find(actions, "sign-in")
	if !ok {
		return &Failure{Message: "sign-in isn't offered now"}
	}
	_, err := c.exec(0, append(slices.Clone(a.Command), "--browser"))
	return err
}
