package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

// TrustStore records which routines are trusted with what.
func (a *App) TrustStore() trust.Store {
	return trust.Store{Path: a.Layout.Trust()}
}

// Approval is what trusting x approves, as it is now: an LLM routine's
// surface, a program's or a watcher's executable and description file.
func (a *App) Approval(x Item) (trust.Approval, error) { return x.approval(a) }

// Trust records x as trusted with what it is now.
func (a *App) Trust(x Item) error {
	ap, err := x.approval(a)
	if err != nil {
		return err
	}
	return a.TrustStore().Trust(map[string]trust.Approval{x.Name(): ap}, time.Now())
}

// Review is how something stands with what I trusted.
type Review struct {
	// Known is whether it was ever trusted; Trusted whether it's trusted as
	// it is now.
	Known, Trusted bool
	// Changes since it was last trusted (empty for a first trust).
	Changes []string
	// Approval is what trusting it records, as it is now.
	Approval trust.Approval
	// read is whether the trust file was read.
	read bool
}

// Review is how x stands with what I trusted. It only reads: before trust
// is first used (no trust file), every LLM routine counts as trusted, as
// first use will make it (InitTrust, called by runs, the scheduler and
// edits).
func (a *App) Review(x Item) (Review, error) {
	var r Review
	f, initialized, err := a.TrustStore().Load()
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
	if r.Approval, err = x.approval(a); err != nil || !ok {
		return r, err
	}
	r.Changes, r.Trusted = rec.ChangesTo(r.Approval), rec.Approves(r.Approval)
	return r, nil
}

// untrusted says in plain words why x may not run for real ("" when it
// may), its changes in format; changed is true when it was trusted before.
func (a *App) untrusted(x Item, format string) (why string, changed bool, err error) {
	r, err := a.Review(x)
	switch {
	case r.read && !r.Known:
		return "not trusted yet", false, nil
	case err != nil || r.Trusted:
		return "", false, err
	}
	return fmt.Sprintf(format, strings.Join(r.Changes, "; ")), true, nil
}

// Untrusted says why x may not run for real and how to fix it, or "" when it may.
func (a *App) Untrusted(x Item) (string, error) {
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

// TrustCommand is the command that reviews and trusts x.
func TrustCommand(x Item) string {
	return product.Command + " " + x.Store().Group + " trust " + x.Name()
}

// TrustProblem says in plain words why x may not run for real ("" when it
// may); changed is true when it was trusted before.
func (a *App) TrustProblem(x Item) (why string, changed bool, err error) {
	return a.untrusted(x, "changed since you trusted it (%s)")
}

// RunConfig is the settings x has whatever its kind.
func (a *App) RunConfig(x *Hook) (RunConfig, error) {
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Values()
	if err != nil {
		return RunConfig{}, err
	}
	c, err := x.action.runConfig(a, vals)
	if err != nil {
		return c, err
	}
	return c, x.Trigger.config(vals, &c)
}

// recordTrustedPermissions records the permissions that what was trusted
// before permissions were declared needs now: it already needed them when
// it was trusted, so turning them into a change to review would only ask
// me again about what I approved. Each record is filled once; ones whose
// routine, hook or watcher doesn't load wait until it does.
func (a *App) recordTrustedPermissions(f *trust.File) error {
	current := map[string][]string{}
	for name, rec := range f.Routines {
		if !rec.Unrecorded() {
			continue
		}
		if x, err := a.FindItem(name); err == nil {
			if ap, err := x.approval(a); err == nil {
				current[name] = ap.Permissions
			}
		}
	}
	if len(current) == 0 {
		return nil
	}
	return a.TrustStore().RecordPermissions(current)
}
