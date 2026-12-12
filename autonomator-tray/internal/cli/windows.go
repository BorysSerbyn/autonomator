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

func (c CLI) AppSettings() ([]contract.SettingState, error) {
	var out []contract.SettingState
	return out, c.call(&out, "settings", "list", "--scope", "app")
}

func (c CLI) SetSetting(key, text string) (contract.SettingState, error) {
	var out contract.SettingState
	return out, c.call(&out, "settings", "set", key, text)
}

func (c CLI) ResetSetting(key string) (contract.SettingState, error) {
	var out contract.SettingState
	return out, c.call(&out, "settings", "reset", key)
}

func (c CLI) OpenApp(app string) error {
	var out map[string]any
	return c.call(&out, "apps", "open", app)
}

func (c CLI) Usage() (contract.UsageReport, error) {
	var out contract.UsageReport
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
