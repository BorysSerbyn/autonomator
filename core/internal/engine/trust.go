package engine

import (
	"errors"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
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
	f, err := a.trustStore().Load()
	if err != nil {
		return trust.Record{}, false, err
	}
	rec, ok := f.Installations[name]
	return rec, ok, nil
}

var forgetTrust = forgetter{left: "but not its trust", forget: func(a *App, d deletion) error {
	defer a.forgetInstalls()
	return a.trustStore().Forget(d.name)
}}

func (a *App) Approval(x Installation) (trust.Approval, error) { return x.approval(a) }

func (a *App) Trust(x Installation) error {
	ap, err := x.approval(a)
	if err != nil {
		return err
	}
	defer a.forgetInstalls()
	return a.trustStore().Trust(map[string]trust.Approval{x.Name(): ap}, time.Now())
}

type Review struct {
	Known, Trusted bool
	Changes        []string
	Approval       trust.Approval
	read           bool
}

func (a *App) Review(x Installation) (Review, error) {
	f, err := a.trustStore().Load()
	if err != nil {
		return Review{}, err
	}
	return a.reviewIn(f, x)
}

func (a *App) reviewIn(f *trust.File, x Installation) (Review, error) {
	rec, ok := f.Installations[x.Name()]
	r := Review{Known: ok, read: true}
	var err error
	r.Approval, err = x.approval(a)
	if err != nil || !ok {
		return r, err
	}
	r.Changes, r.Trusted = r.Approval.Changes(rec.Approval), r.Approval.Equal(rec.Approval)
	return r, nil
}

func (r Review) why() string {
	switch {
	case !r.Known:
		return "not trusted yet"
	case !r.Trusted:
		return "changed since you trusted it (" + strings.Join(r.Changes, "; ") + ")"
	}
	return ""
}

func (r Review) state(x Installation, err error) (why string, p *problem.Problem) {
	switch why = r.why(); {
	case r.read && !r.Known:
	case err != nil:
		return "", &problem.Problem{What: "can't be checked: " + err.Error()}
	case why == "":
		return "", nil
	}
	return why, &problem.Problem{What: "isn't trusted (" + why + ")", Fix: TrustCommand(x)}
}

func (a *App) notTrusted(x Installation) (why string, p *problem.Problem) {
	r, err := a.Review(x)
	return r.state(x, err)
}

func (a *App) Untrusted(x Installation) (string, error) {
	switch why, p := a.notTrusted(x); {
	case why != "":
		return why + ": review it with `" + TrustCommand(x) + "`", nil
	case p != nil:
		return "", errors.New(p.What)
	}
	return "", nil
}

func TrustCommand(x Installation) string {
	return product.Command + " " + x.Store().Name() + " trust " + x.Name()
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
	return a, unlock, nil
}
