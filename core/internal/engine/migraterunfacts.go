package engine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func runFactsApart(a *App, _ secrets.Store) error {
	if _, err := os.Stat(a.Layout.formerRunFacts()); err == nil {
		return nil
	}
	raw, err := os.ReadFile(a.Layout.formerRunStatus())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var old struct {
		Routines []map[string]json.RawMessage `json:"routines"`
		Remotes  json.RawMessage              `json:"remotes"`
	}
	if json.Unmarshal(raw, &old) != nil {
		return nil
	}
	hooks := map[string]map[string]json.RawMessage{}
	for _, e := range old.Routines {
		var name string
		if json.Unmarshal(e["name"], &name) != nil || name == "" {
			continue
		}
		kept := map[string]json.RawMessage{}
		for _, key := range []string{"lastRun", "gaps", "oldestGap", "catchingUp", "healthResetAt"} {
			if v, ok := e[key]; ok {
				kept[key] = v
			}
		}
		hooks[name] = kept
	}
	facts := map[string]any{"hooks": hooks}
	if len(old.Remotes) > 0 {
		facts["remotes"] = old.Remotes
	}
	return atomicfile.WriteJSON(a.Layout.formerRunFacts(), facts)
}

func noRedFile(a *App, _ secrets.Store) error {
	if err := os.Remove(a.Layout.in("red.json")); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
