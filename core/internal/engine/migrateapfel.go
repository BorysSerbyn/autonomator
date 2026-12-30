package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

const formerApfelPort = "11434"

var formerApfel = map[string]string{
	"app.yaml": "c220a9bb887e1c903cff988167ad70c9a26890224f399c6362ec4280a8651ada",
	"running":  "d71c2fef0a222912dffc1917ee77ae8f34a5738e011e9dd5b285eb274596ac06",
	"start":    "24e4643a6a463579626ab77aff596a8d90de3aaa03d4e5e769287b3c3d5fb265",
	"stop":     "8f28865c791c8b1ef4c2949a837a7c64fe35a75421016e88beff088bd73cc951",
}

func apfelOffOllamasPort(a *App, _ secrets.Store) error {
	l := a.Layout
	if l.hasFormerApfel() {
		if err := a.replacesFormerApfel(); err != nil {
			return leftAsIs(fmt.Errorf("the app %s, to move off Ollama's port: %w", formerAppleServer, err))
		}
	}
	if !l.hasApfelNow() {
		return nil
	}
	names, err := providers.Names(l.Providers())
	left := leftAsIs(err)
	for _, name := range names {
		d, err := providers.ReadIn(l.Providers(), name)
		if err != nil || d.API.App != formerAppleServer {
			continue
		}
		if u, err := url.Parse(d.API.URL); err == nil && u.Port() == formerApfelPort {
			left = errors.Join(left, leftAsIs(providers.Set(l.Providers(), name, api.URLField, api.ApfelURL)))
		}
	}
	return left
}

func (l Layout) hasFormerApfel() bool {
	return l.apfelIs(func(file string) string { return formerApfel[file] })
}

func (l Layout) hasApfelNow() bool {
	return l.apfelIs(func(file string) string {
		text, _ := fs.ReadFile(api.Apfel(), file)
		return programs.ChecksumText(string(text))
	})
}

func (l Layout) apfelIs(sum func(file string) string) bool {
	for file := range formerApfel {
		if is, err := programs.Checksum(filepath.Join(l.Apps(), formerAppleServer, file)); err != nil || is != sum(file) {
			return false
		}
	}
	return true
}

func (a *App) replacesFormerApfel() error {
	g, err := a.state()
	if err != nil {
		return err
	}
	l, key := a.Layout, Apps.key(formerAppleServer)
	was, err := apps.ReadIn(l.Apps(), formerAppleServer)
	if err != nil {
		return err
	}
	o := g.at(Apps, formerAppleServer)
	if o == nil {
		return g.missing(Apps, formerAppleServer)
	}
	rec := o.installed().trusted.Load()
	trusted := rec != nil && rec.Equal(appApproval(was))
	if trusted {
		if err := was.RunScript(context.Background(), was.Stop, scriptTimeout); err != nil {
			return fmt.Errorf("its stop script: %w", err)
		}
	}
	if err := l.placeApfel(); err != nil || !trusted {
		return err
	}
	is, err := apps.ReadIn(l.Apps(), formerAppleServer)
	if err != nil {
		return err
	}
	err = g.edit(key, func(raw json.RawMessage) (json.RawMessage, error) {
		var saved savedExternalApp
		if err := json.Unmarshal(raw, &saved); err != nil {
			return nil, err
		}
		saved.Trust = &trust.Record{Approval: appApproval(is).Normalized(), TrustedAt: time.Now()}
		return json.Marshal(saved)
	})
	return errors.Join(err, g.save())
}

func (l Layout) placeApfel() error {
	staged, err := os.MkdirTemp(l.Apps(), "."+formerAppleServer+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staged) }()
	for file := range formerApfel {
		text, err := fs.ReadFile(api.Apfel(), file)
		if err == nil {
			err = os.WriteFile(filepath.Join(staged, file), text, 0o700)
		}
		if err != nil {
			return err
		}
	}
	text, err := fs.ReadFile(api.Apfel(), apps.File)
	if err != nil {
		return err
	}
	return programs.Place(staged, l.Apps(), formerAppleServer, apps.File, text)
}
