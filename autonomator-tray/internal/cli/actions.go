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
	a, ok := Find(actions, name)
	if !ok {
		return &Failure{Message: name + " isn't offered now"}
	}
	return c.Take(out, a, extra...)
}

func (c CLI) Await(out any, actions []contract.Action, name string, extra ...string) error {
	a, ok := Find(actions, name)
	if !ok {
		return &Failure{Message: name + " isn't offered now"}
	}
	return c.take(0, out, a, extra)
}

func (c CLI) Take(out any, a contract.Action, extra ...string) error {
	return c.take(c.timeout(), out, a, extra)
}

func (c CLI) take(limit time.Duration, out any, a contract.Action, extra []string) error {
	if a.Name == "sign-in" {
		args := slices.Clone(a.Command)
		if !slices.Contains(args, "--browser") {
			args = append(args, "--browser")
		}
		_, err := c.exec(0, args)
		return err
	}
	if out == nil {
		out = new(any)
	}
	return c.callWithin(limit, out, append(append(slices.Clone(a.Command), extra...), "--json")...)
}
