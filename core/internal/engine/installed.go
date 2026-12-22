package engine

import (
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type UserDefined interface {
	statustree.UserDefined
	installed() *Installed
}

type Installed struct {
	g       *graph
	store   Store
	name    string
	trusted atomic.Pointer[trust.Record]
}

func (in *Installed) Name() string          { return in.name }
func (in *Installed) installed() *Installed { return in }
func (*Installed) DefinedByAFile()          {}

func (in *Installed) joined(g *graph) { in.g = g }

func (in *Installed) loaded() (Installation, *problem.Problem) {
	if in.g == nil {
		return nil, notLoaded()
	}
	a := in.g.app
	if why := a.takenElsewhere(in.name, in.store); !why.IsZero() {
		return nil, &problem.Problem{What: said.T("doesn't load: ", why, ": delete one (neither runs until then)"), Severity: problem.Error}
	}
	x, err := in.store.read(a, in.name)
	switch {
	case err == nil:
		return x, nil
	case !in.store.Exists(a, in.name):
		return nil, &problem.Problem{What: said.T("isn't installed"), Fix: in.store.installFix(in.name), Severity: problem.Error}
	}
	return nil, &problem.Problem{What: said.T("doesn't load: ", said.TextOf(err)), Severity: problem.Error}
}

type savedInstallation struct {
	Trust *trust.Record `json:"trust,omitempty"`
}

func (in *Installed) saved() any {
	if t := in.trusted.Load(); t != nil {
		return savedInstallation{Trust: t}
	}
	return nil
}

func (in *Installed) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedInstallation](states, key)
	in.trusted.Store(v.Trust)
	return err
}

type keepsLogs interface {
	forgotten(g *graph) error
}

func (g *graph) forget(name string) (effect, error) {
	gone := changed()
	var errs []error
	for _, n := range allKept[UserDefined](g) {
		if n.Name() != name {
			continue
		}
		if logs, ok := n.(keepsLogs); ok {
			errs = append(errs, logs.forgotten(g))
		}
		g.mu.Lock()
		g.drop(n.Key())
		g.mu.Unlock()
		gone.nodes = append(gone.nodes, n)
	}
	return gone, errors.Join(errs...)
}

func (g *graph) owner(name string) (UserDefined, error) {
	if o := g.installedOwner(name); o != nil {
		return o, nil
	}
	return nil, fmt.Errorf("nothing named %q is installed", name)
}

func (g *graph) installation(name string) (UserDefined, Installation, error) {
	o, err := g.owner(name)
	if err != nil {
		return nil, nil, err
	}
	x, p := o.installed().loaded()
	if p != nil {
		return nil, nil, p.Err()
	}
	return o, x, nil
}

func (g *graph) installationIn(s Store, name string) (UserDefined, Installation, error) {
	if _, err := g.app.find(s, name); err != nil {
		return nil, nil, err
	}
	return g.installation(name)
}

func (g *graph) trustRecord(name string) *trust.Record {
	if o := g.installedOwner(name); o != nil {
		return o.installed().trusted.Load()
	}
	return nil
}

func (g *graph) installedOwner(name string) UserDefined {
	for _, o := range installed[UserDefined](g) {
		if o.Name() == name {
			return o
		}
	}
	return nil
}
