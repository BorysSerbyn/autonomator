package engine

import (
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func (a *App) trustedRecord(name string) (trust.Record, bool, error) {
	records, err := a.trustRecords()
	rec, ok := records[name]
	return rec, ok, err
}

var forgetTrust = forgetter{left: "but not its trust", forget: func(a *App, d deletion) error {
	defer a.Reread()
	return a.change(&trustForgotten{Name: d.name})
}}

func (a *App) Approval(x Installation) (trust.Approval, error) { return x.approval(a) }

func (a *App) Trust(x Installation) error {
	ap, err := x.approval(a)
	if err != nil {
		return err
	}
	return a.TrustWith(map[string]trust.Approval{x.Name(): ap})
}

func (a *App) TrustWith(approvals map[string]trust.Approval) error {
	if len(approvals) == 0 {
		return nil
	}
	defer a.Reread()
	return a.change(&trusted{Approvals: approvals, At: time.Now()})
}

type Review struct {
	Known, Trusted bool
	Changes        []string
	Approval       trust.Approval
	read           bool
}

func (a *App) Review(x Installation) (Review, error) {
	records, err := a.trustRecords()
	if err != nil {
		return Review{}, err
	}
	return a.reviewIn(records, x)
}

func (a *App) reviewIn(records map[string]trust.Record, x Installation) (Review, error) {
	rec, ok := records[x.Name()]
	r := Review{Known: ok, read: true}
	var err error
	r.Approval, err = x.approval(a)
	if err != nil || !ok {
		return r, err
	}
	r.Changes, r.Trusted = r.Approval.Changes(rec.Approval), r.Approval.Equal(rec.Approval)
	return r, nil
}

func (r Review) why() said.Text {
	switch {
	case !r.Known:
		return said.T("not trusted yet")
	case !r.Trusted:
		return said.T("changed since you trusted it (" + strings.Join(r.Changes, "; ") + ")")
	}
	return said.Text{}
}

func (r Review) state(x Installation, err error) (why said.Text, p *problem.Problem) {
	switch why = r.why(); {
	case r.read && !r.Known:
	case err != nil:
		return said.Text{}, &problem.Problem{What: said.T("can't be checked: " + err.Error()), Severity: problem.Error}
	case why.IsZero():
		return said.Text{}, nil
	}
	return why, &problem.Problem{What: said.T("isn't trusted (", why, ")"), Fix: TrustCommand(x), Severity: problem.Error, Setup: true}
}

func (a *App) notTrusted(x Installation) (why said.Text, p *problem.Problem) {
	r, err := a.Review(x)
	return r.state(x, err)
}

func (a *App) Untrusted(x Installation) (said.Text, error) {
	switch why, p := a.notTrusted(x); {
	case !why.IsZero():
		return said.T(why, ": review it with `", TrustCommand(x), "`"), nil
	case p != nil:
		return said.Text{}, &said.Error{Text: p.What}
	}
	return said.Text{}, nil
}

func TrustCommand(x Installation) said.Text {
	return said.T(said.Cmd(x.Store().Name(), "trust", x.Name()))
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

const trustKey = "trust:"

type trusted struct {
	Approvals map[string]trust.Approval
	At        time.Time
}

func (c *trusted) Apply(a *App) error {
	records := map[string]trust.Record{}
	for name, ap := range c.Approvals {
		records[trustKey+name] = trust.Record{Approval: ap.Normalized(), TrustedAt: c.At}
	}
	return atomicfile.Save(a.Layout.State(), records)
}

type trustForgotten struct{ Name string }

func (c *trustForgotten) Apply(a *App) error {
	return atomicfile.Forget(a.Layout.State(), trustKey+c.Name)
}

func (a *App) trustRecords() (map[string]trust.Record, error) {
	s, err := a.states()
	if err != nil {
		return nil, err
	}
	out := map[string]trust.Record{}
	for _, key := range s.Keys(trustKey) {
		if out[strings.TrimPrefix(key, trustKey)], err = atomicfile.Load[trust.Record](s, key); err != nil {
			return nil, err
		}
	}
	return out, nil
}
