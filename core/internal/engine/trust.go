package engine

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func (a *App) trustStore() trust.Store {
	return trust.Store{Path: a.Layout.Trust()}
}

func (a *App) trustedRecord(name string) (trust.Record, bool, error) {
	f, _, err := a.trustStore().Load()
	if err != nil {
		return trust.Record{}, false, err
	}
	rec, ok := f.Routines[name]
	return rec, ok, nil
}

var forgetTrust = forgetter{left: "but not its trust", forget: func(a *App, d deletion) error {
	return a.trustStore().Forget(d.name)
}}

func (a *App) Approval(x Installation) (trust.Approval, error) { return x.approval(a) }

func (a *App) Trust(x Installation) error {
	ap, err := x.approval(a)
	if err != nil {
		return err
	}
	return a.trustStore().Trust(map[string]trust.Approval{x.Name(): ap}, time.Now())
}

type Review struct {
	Known, Trusted bool
	Changes        []string
	Approval       trust.Approval
	read, approved bool
}

func (a *App) Review(x Installation) (Review, error) {
	var r Review
	f, initialized, err := a.trustStore().Load()
	if err != nil {
		return r, err
	}
	r.read = true
	if !initialized && x.Store().firstUse {
		r.Known, r.Trusted = true, true
		return r, nil
	}
	rec, ok := f.Routines[x.Name()]
	r.Known = ok
	r.Approval, err = x.approval(a)
	r.approved = err == nil
	if err != nil || !ok {
		return r, err
	}
	r.Changes, r.Trusted = rec.ChangesTo(r.Approval), rec.Approves(r.Approval)
	return r, nil
}

func (a *App) untrusted(x Installation, format string) (why string, changed bool, err error) {
	r, err := a.Review(x)
	switch {
	case r.read && !r.Known:
		return "not trusted yet", false, nil
	case err != nil || r.Trusted:
		return "", false, err
	}
	return fmt.Sprintf(format, strings.Join(r.Changes, "; ")), true, nil
}

func (a *App) Untrusted(x Installation) (string, error) {
	why, changed, err := a.TrustProblem(x)
	switch {
	case err != nil || why == "":
		return why, err
	case changed:
		return fmt.Sprintf("%s: review it with `%s`", why, TrustCommand(x)), nil
	default:
		return fmt.Sprintf("%s: review what it can reach with `%s`", why, TrustCommand(x)), nil
	}
}

func TrustCommand(x Installation) string {
	return product.Command + " " + x.Store().Group + " trust " + x.Name()
}

func (a *App) TrustProblem(x Installation) (why string, changed bool, err error) {
	return a.untrusted(x, "changed since you trusted it (%s)")
}

func (a *App) recordTrustedPermissions(f *trust.File) error {
	current := map[string][]string{}
	for name, rec := range f.Routines {
		if !rec.Unrecorded() {
			continue
		}
		if x, err := a.FindInstallation(name); err == nil {
			if ap, err := x.approval(a); err == nil {
				current[name] = ap.Permissions
			}
		}
	}
	if len(current) == 0 {
		return nil
	}
	return a.trustStore().RecordPermissions(current)
}

func (a *App) InitTrust() error {
	if f, ok, err := a.trustStore().Load(); ok || err != nil {
		if err != nil {
			return err
		}
		return a.recordTrustedPermissions(f)
	}
	installations, _, err := llmStore.load(a.Layout)
	if err != nil {
		return err
	}
	current := map[string]trust.Approval{}
	for _, x := range installations {
		if ap, err := x.approval(a); err == nil {
			current[x.Name()] = ap
		}
	}
	return a.trustStore().Init(current, time.Now())
}

func LoadForEdit(path string, plugins []pluginapi.Plugin, secrets secrets.Store) (a *App, unlock func(), err error) {
	files := LayoutOf(path)
	if err := os.MkdirAll(files.Data(), 0o700); err != nil {
		return nil, nil, err
	}
	unlock, err = filelock.Lock(files.EditLock(), true)
	if err != nil {
		return nil, nil, err
	}
	if a, err = Load(path, plugins, secrets); err != nil {
		unlock()
		return nil, nil, err
	}
	if err := a.InitTrust(); err != nil {
		unlock()
		return nil, nil, err
	}
	return a, unlock, nil
}
