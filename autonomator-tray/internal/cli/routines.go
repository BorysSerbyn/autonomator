package cli

import (
	"cmp"
	"strconv"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func (c CLI) Routines() ([]contract.HookView, error) {
	var out []contract.HookView
	return out, c.call(&out, "routines", "list")
}

func (c CLI) Hooks() ([]contract.HookView, error) {
	var out []contract.HookView
	return out, c.call(&out, "hooks", "list")
}

func (c CLI) Routine(section, name string) (contract.HookView, error) {
	var out contract.HookView
	return out, c.call(&out, cmp.Or(section, "routines"), "show", name)
}

func (c CLI) RoutineSettings(name string) ([]contract.SettingState, error) {
	var out []contract.SettingState
	return out, c.call(&out, "settings", "list", "--routine", name)
}

func (c CLI) Runs(routine string, limit int) ([]contract.RunSummary, error) {
	var out contract.RunsPage
	return out.Runs, c.call(&out, "runs", routine, "--limit", strconv.Itoa(limit))
}

func (c CLI) Run(id string) (contract.RunRecord, error) {
	var out contract.RunRecord
	return out, c.call(&out, "runs", "show", id)
}

func (c CLI) Memories(routine string) ([]contract.Memory, error) {
	var out []contract.Memory
	return out, c.call(&out, "memory", "list", "--routine", routine)
}

func (c CLI) AddMemory(routine, text string) error {
	_, err := c.Exec("memory", "add", "--routine", routine, "--json", "--", text)
	return err
}

func (c CLI) RemoveMemory(id string) error {
	_, err := c.Exec("memory", "rm", id)
	return err
}
