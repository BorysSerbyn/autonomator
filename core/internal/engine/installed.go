package engine

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type UserDefined interface {
	savedThing
	takesWhatsItsOwn
	statustree.Reading
	present() bool
	installed() *Installed
	defined() Installation
	take(x Installation, why *unloaded) bool
	hasAFile
	dropLogs() error
}

type Installed struct {
	elements
	ownFile
	store    Store
	name     string
	unloaded atomic.Pointer[unloaded]
	trusted  atomic.Pointer[trust.Record]
	template atomic.Pointer[installs.Record]
	fileGone atomic.Pointer[time.Time]
}

type installedWith[D any, P interface {
	*D
	Installation
}] struct {
	Installed
	definition atomic.Pointer[D]
}

type unloaded struct {
	path     string
	why      said.Text
	source   string
	contents string
}

func (in *Installed) Name() string          { return in.name }
func (in *Installed) installed() *Installed { return in }
func (*Installed) DefinedByAFile()          {}

func (in *Installed) notLoading(defined bool) *problem.Problem {
	if u := in.unloaded.Load(); u != nil {
		return &problem.Problem{What: said.T("doesn't load: ", u.why), Severity: problem.Error}
	}
	if !defined {
		return &problem.Problem{What: said.T("isn't installed"), Fix: in.store.installFix(in.name), Severity: problem.Error}
	}
	return nil
}

func (in *installedWith[D, P]) defined() Installation {
	if d := in.definition.Load(); d != nil {
		return P(d)
	}
	return nil
}

func (in *installedWith[D, P]) present() bool {
	return in.defined() != nil || in.unloaded.Load() != nil
}

func (in *installedWith[D, P]) take(x Installation, why *unloaded) bool {
	d, _ := x.(P)
	moved := in.fileThere(d != nil || why != nil)
	was := in.definition.Load()
	if same(was, (*D)(d)) && same(in.unloaded.Load(), why) {
		return moved
	}
	if d == nil {
		in.unloaded.Store(why)
		in.definition.Store(nil)
	} else {
		in.definition.Store(d)
		in.unloaded.Store(nil)
	}
	return true
}

func hasFile(o UserDefined) bool { return o.defined() != nil || o.installed().unloaded.Load() != nil }

type savedInstallation struct {
	Trust    *trust.Record    `json:"trust,omitempty"`
	Template *installs.Record `json:"template,omitempty"`
	FileGone *time.Time       `json:"fileGone,omitempty"`
}

func (v savedInstallation) empty() bool { return v.Trust == nil && v.Template == nil }

func (in *Installed) kept() savedInstallation {
	return savedInstallation{Trust: in.trusted.Load(), Template: in.template.Load(), FileGone: in.fileGone.Load()}
}

func (in *Installed) keep(v savedInstallation) {
	in.trusted.Store(v.Trust)
	in.template.Store(v.Template)
	in.fileGone.Store(v.FileGone)
}

func (in *Installed) goneBefore(t time.Time) bool {
	at := in.fileGone.Load()
	return at != nil && at.Before(t)
}

func (in *Installed) fileMissing() bool { return in.fileGone.Load() != nil }

func (in *Installed) fileThere(there bool) (moved bool) {
	was := in.fileGone.Load()
	switch {
	case there && was != nil:
		in.fileGone.Store(nil)
	case !there && was == nil:
		now := time.Now()
		in.fileGone.Store(&now)
	}
	return there != (was == nil)
}

func holdsItself(o savedThing, going bool, needs Dependencies) []statustree.Node {
	out := needs.nodes()
	if going || o.saved() != nil {
		out = append(out, o)
	}
	return out
}

func (g *graph) keptIn(s Store, name string) UserDefined {
	o, _ := g.exists.At(s.key(name)).(UserDefined)
	return o
}

func (g *graph) at(s Store, name string) UserDefined {
	if o := g.keptIn(s, name); o != nil && hasFile(o) {
		return o
	}
	return nil
}

func (g *graph) installedOwner(name string) UserDefined {
	for _, s := range stores {
		if o := g.at(s, name); o != nil {
			return o
		}
	}
	return nil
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
	x := o.defined()
	if x == nil {
		return nil, nil, o.installed().notLoading(false).Err()
	}
	return o, x, nil
}

func (g *graph) installationIn(s Store, name string) (UserDefined, Installation, error) {
	if o := g.at(s, name); o != nil {
		if x := o.defined(); x != nil {
			return o, x, nil
		}
		if b := brokenOf(o); b != nil {
			return nil, nil, *b
		}
	}
	var have []string
	for _, o := range installed[UserDefined](g) {
		if o.installed().store == s && o.defined() != nil {
			have = append(have, o.Name())
		}
	}
	return nil, nil, s.missing(g.app, name, have)
}
