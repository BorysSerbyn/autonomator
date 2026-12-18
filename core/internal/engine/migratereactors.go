package engine

import (
	"encoding/json"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func reactorsFromTheirFirstTree(a *App, _ secrets.Store) error {
	if migratedUpTo(a.Layout) == 0 {
		return nil
	}
	if filelock.Held(a.Layout.DaemonLock()) {
		return leftAsIs(errors.New("the status reactors: left for the daemon, which starts them from the first status they hear when it next starts"))
	}
	states, err := atomicfile.ReadStates(a.Layout.State())
	if err != nil {
		return err
	}
	for _, key := range []string{"reactor:notify of status changes", "reactor:log status changes"} {
		states[key] = json.RawMessage("null")
	}
	return atomicfile.Save(a.Layout.State(), states)
}
