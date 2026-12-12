package cli

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

func (c CLI) Setup() (contract.SetupOutput, error) {
	var out contract.SetupOutput
	return out, c.call(&out, "setup")
}

func (c CLI) Templates() ([]contract.TemplateInfo, error) {
	var out []contract.TemplateInfo
	return out, c.call(&out, "templates", "list")
}

type Value struct{ Name, Value string }

func (c CLI) InstallTemplate(id string, values []Value) error {
	args := []string{"templates", "install", id}
	for _, v := range values {
		args = append(args, "--set", v.Name+"="+v.Value)
	}
	var out map[string]any
	return c.call(&out, args...)
}

func (c CLI) AppSettings() ([]contract.State, error) {
	var out []contract.State
	return out, c.call(&out, "settings", "list", "--scope", "app")
}

func (c CLI) SetSetting(key, text string) (contract.State, error) {
	var out contract.State
	return out, c.call(&out, "settings", "set", key, text)
}

func (c CLI) ResetSetting(key string) (contract.State, error) {
	var out contract.State
	return out, c.call(&out, "settings", "reset", key)
}

func (c CLI) SignIn(server string, kind ...string) error {
	args := []string{"auth", "login", server, "--browser"}
	for _, k := range kind {
		args = append(args, "--kind", k)
	}
	_, err := c.exec(0, args)
	return err
}

func (c CLI) TrustCheck(routine string) (contract.HookView, error) {
	var out contract.HookView
	return out, c.call(&out, "routines", "trust", routine, "--check")
}

func (c CLI) TurnOn(routine string) error {
	var out contract.HookView
	return c.call(&out, "routines", "trust", routine, "--yes", "--resume")
}

func ConfirmTitle(review contract.HookView) string {
	if review.Trusted {
		return "Turn On"
	}
	return "Trust and Turn On"
}

func (c CLI) ConnectClaudeCode() error {
	var out map[string]any
	return c.call(&out, "mcp", "connect")
}

func (c CLI) InstallStatusLine() error {
	var out map[string]any
	return c.call(&out, "usage", "statusline", "install")
}

func (c CLI) OpenApp(app string) error {
	var out map[string]any
	return c.call(&out, "apps", "open", app)
}

func (c CLI) Usage() (contract.Report, error) {
	var out contract.Report
	return out, c.call(&out, "usage")
}

func (c CLI) LoginItems() (contract.LoginItemsOutput, error) {
	var out contract.LoginItemsOutput
	return out, c.call(&out, "login-items", "status")
}

func (c CLI) SetStartAtLogin(on bool) (contract.LoginItemsOutput, error) {
	verb := "disable"
	if on {
		verb = "enable"
	}
	var out contract.LoginItemsOutput
	return out, c.call(&out, "login-items", verb)
}
