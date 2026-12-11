package engine

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type externalApp struct{ d apps.ExternalApp }

func (x *externalApp) Name() string                 { return x.d.Name }
func (x *externalApp) Path() string                 { return x.d.Path }
func (x *externalApp) Description() string          { return x.d.Description }
func (x *externalApp) Source() string               { return x.d.Source }
func (x *externalApp) Settings() []settings.Setting { return nil }
func (x *externalApp) Store() *Store                { return externalAppStore }
func (x *externalApp) secrets() []programs.Secret   { return nil }
func (x *externalApp) needs(*App) []need            { return nil }

func (x *externalApp) approval(*App) (trust.Approval, error) {
	start, err := programs.Checksum(x.d.Start)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its start script can't be read: %w", err)
	}
	stop, err := programs.Checksum(x.d.Stop)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its stop script can't be read: %w", err)
	}
	return trust.Approval{ExternalApp: &trust.ExternalApp{Process: x.d.Process, Start: start, Stop: stop,
		Description: programs.ChecksumText(x.d.Source)}}, nil
}

func init() {
	externalAppStore.load = folderLoad(externalAppStore, apps.In, func(Layout) func(apps.ExternalApp) Installation {
		return func(d apps.ExternalApp) Installation { return &externalApp{d: d} }
	})
	externalAppStore.add = func(a *App, name, from string, replace bool) (string, error) {
		d, err := a.AddExternalApp(name, from, replace)
		return d.Path, err
	}
}

func ExternalAppInstallation(d apps.ExternalApp) Installation { return &externalApp{d: d} }

func (a *App) AddExternalApp(name, from string, replace bool) (apps.ExternalApp, error) {
	return add(a, externalAppStore, apps.In(a.Layout.Apps()), name, from, replace, nil)
}

func (a *App) ExternalApps() ([]apps.ExternalApp, []Broken, error) {
	installations, broken, err := a.group(GroupApps)
	var out []apps.ExternalApp
	for _, x := range as[*externalApp](installations) {
		out = append(out, x.d)
	}
	return out, broken, err
}

func (a *App) FindExternalApp(name string) (apps.ExternalApp, error) {
	x, err := findAs[*externalApp](a, GroupApps, name)
	if err != nil {
		return apps.ExternalApp{}, err
	}
	return x.d, nil
}
