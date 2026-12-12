package cli

import (
	"strconv"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func (c CLI) Routines() ([]contract.HookView, error) {
	var out []contract.HookView
	return out, c.call(&out, "routines", "list")
}

func (c CLI) Routine(name string) (contract.HookView, error) {
	var out contract.HookView
	return out, c.call(&out, "routines", "show", name)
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

func (c CLI) StartRun(routine string, dryRun bool) error {
	args := []string{"start", routine}
	if dryRun {
		args = append(args, "--dry-run")
	}
	var out map[string]any
	return c.call(&out, args...)
}

func (c CLI) StopRun(routine string) error {
	var out map[string]any
	return c.call(&out, "stop", routine)
}

func (c CLI) SetPaused(routine string, paused bool) error {
	verb := "resume"
	if paused {
		verb = "pause"
	}
	var out map[string]any
	return c.call(&out, "routines", verb, routine)
}

func (c CLI) DeleteRoutine(routine string) error {
	var out map[string]any
	return c.call(&out, "routines", "delete", routine)
}

func (c CLI) CatchUp(name string, hook, dryRun bool) (contract.CatchUpOutput, error) {
	args := []string{group(hook), "catch-up", name}
	if dryRun {
		args = append(args, "--dry-run")
	}
	var out contract.CatchUpOutput
	return out, c.call(&out, args...)
}

func (c CLI) DismissAll(name string, hook bool) (contract.DismissOutput, error) {
	var out contract.DismissOutput
	return out, c.call(&out, group(hook), "dismiss", name, "--all")
}

func (c CLI) Trust(routine string) (contract.HookView, error) {
	var out contract.HookView
	return out, c.call(&out, "routines", "trust", routine, "--yes")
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
