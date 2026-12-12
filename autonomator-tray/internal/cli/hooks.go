package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func DataText(e contract.Event) string {
	if len(e.Data) == 0 {
		return ""
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(e.Data); err != nil {
		return fmt.Sprint(e.Data)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (c CLI) Hooks() ([]contract.HookView, error) {
	var out []contract.HookView
	return out, c.call(&out, "hooks", "list")
}

func (c CLI) Hook(name string) (contract.HookView, error) {
	var out contract.HookView
	return out, c.call(&out, "hooks", "show", name)
}

func (c CLI) HookTrustCheck(name string) (contract.HookView, error) {
	var out contract.HookView
	return out, c.call(&out, "hooks", "trust", name, "--check")
}

func (c CLI) TrustHook(name string, turnOn bool) error {
	args := []string{"hooks", "trust", name, "--yes"}
	if turnOn {
		args = append(args, "--resume")
	}
	var out contract.HookView
	return c.call(&out, args...)
}

func (c CLI) SetHookPaused(name string, paused bool) error {
	verb := "resume"
	if paused {
		verb = "pause"
	}
	var out map[string]any
	return c.call(&out, "hooks", verb, name)
}

func (c CLI) DeleteHook(name string) error {
	var out map[string]any
	return c.call(&out, "hooks", "delete", name)
}

func (c CLI) FireHook(name, event string, dryRun bool) (contract.RunOutput, error) {
	args := []string{"hooks", "fire", name, "--event-json", event}
	if dryRun {
		args = append(args, "--dry-run")
	}
	stdout, err := c.exec(0, append(args, "--json"))
	var out contract.RunOutput
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(stdout, &out); err != nil {
		return out, &Failure{Message: fmt.Sprintf("%s answered something unexpected: %v", c.Command, err)}
	}
	return out, nil
}

func (c CLI) Streams() ([]contract.StreamView, error) {
	var out []contract.StreamView
	return out, c.call(&out, "streams", "list")
}

func (c CLI) Stream(name string) (contract.StreamView, error) {
	var out contract.StreamView
	return out, c.call(&out, "streams", "show", name)
}

func (c CLI) StreamTrustCheck(name string) (contract.StreamView, error) {
	var out contract.StreamView
	return out, c.call(&out, "streams", "trust", name, "--check")
}

func (c CLI) TrustStream(name string) error {
	var out contract.StreamView
	return c.call(&out, "streams", "trust", name, "--yes")
}

func (c CLI) SetStreamPaused(name string, paused bool) error {
	verb := "resume"
	if paused {
		verb = "pause"
	}
	var out map[string]any
	return c.call(&out, "streams", verb, name)
}

func (c CLI) DeleteStream(name string) error {
	var out map[string]any
	return c.call(&out, "streams", "delete", name)
}
