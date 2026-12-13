package cli

import (
	"strconv"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func (c CLI) Hooks() ([]contract.HookView, error) {
	var out []contract.HookView
	return out, c.call(&out, "automations", "list")
}

func (c CLI) Hook(name string) (contract.HookView, error) {
	var out contract.HookView
	return out, c.call(&out, "automations", "show", name)
}

func (c CLI) HookSettings(name string) ([]contract.SettingState, error) {
	var out []contract.SettingState
	return out, c.call(&out, "settings", "list", "--routine", name)
}

func (c CLI) Runs(name string, limit int) ([]contract.RunSummary, error) {
	var out contract.RunsPage
	return out.Runs, c.call(&out, "runs", name, "--limit", strconv.Itoa(limit))
}

func (c CLI) Run(id string) (contract.RunRecord, error) {
	var out contract.RunRecord
	return out, c.call(&out, "runs", "show", id)
}

func (c CLI) Memories(name string) ([]contract.Memory, error) {
	var out []contract.Memory
	return out, c.call(&out, "memory", "list", "--routine", name)
}

func (c CLI) AddMemory(name, text string) error {
	_, err := c.Exec("memory", "add", "--routine", name, "--json", "--", text)
	return err
}

func (c CLI) RemoveMemory(id string) error {
	_, err := c.Exec("memory", "rm", id)
	return err
}
