package engine

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type definedByFile interface {
	takesWhatsItsOwn
	statustree.UserDefined
	statustree.Reading
	hasAFile
	present() bool
	fromFile() *FromFile
	says() Definition
	take(x Definition, why *unloaded) bool
}

type needsTrust interface {
	definedByFile
	savedThing
	installed() *Installed
	kind() Store
	defined() Installation
	dropLogs() error
}

type FromFile struct {
	elements
	ownFile
	store    fileStore
	name     string
	unloaded atomic.Pointer[unloaded]
}

type fromFileWith[D any, P interface {
	*D
	Definition
}] struct {
	FromFile
	definition atomic.Pointer[D]
}

type unloaded struct {
	path     string
	why      said.Text
	source   string
	contents string
}

func (f *FromFile) Name() string        { return f.name }
func (f *FromFile) fromFile() *FromFile { return f }
func (*FromFile) DefinedByAFile()       {}

func (f *FromFile) notLoading(defined bool) *problem.Problem {
	if u := f.unloaded.Load(); u != nil {
		return &problem.Problem{What: said.T("doesn't load: ", u.why), Fix: said.T("fix " + u.path + ", or delete it"), Severity: problem.Error}
	}
	if !defined {
		return &problem.Problem{What: said.T("isn't installed"), Fix: f.store.installFix(f.name), Severity: problem.Error}
	}
	return nil
}

func (f *fromFileWith[D, P]) says() Definition {
	if d := f.definition.Load(); d != nil {
		return P(d)
	}
	return nil
}

func (f *fromFileWith[D, P]) present() bool { return f.says() != nil || f.unloaded.Load() != nil }

func (f *fromFileWith[D, P]) take(x Definition, why *unloaded) bool {
	d, _ := x.(P)
	if same(f.definition.Load(), (*D)(d)) && same(f.unloaded.Load(), why) {
		return false
	}
	if d == nil {
		f.unloaded.Store(why)
		f.definition.Store(nil)
	} else {
		f.definition.Store(d)
		f.unloaded.Store(nil)
	}
	return true
}

func calledByKey(key string) string { return strings.Replace(key, ":", " ", 1) }

func hasFile(o definedByFile) bool { return o.says() != nil || o.fromFile().unloaded.Load() != nil }

type Installed struct {
	trusted  atomic.Pointer[trust.Record]
	template atomic.Pointer[installs.Record]
	fileGone atomic.Pointer[time.Time]
}

type installedWith[D any, P interface {
	*D
	Installation
}] struct {
	fromFileWith[D, P]
	Installed
}

func (in *Installed) installed() *Installed { return in }

func (in *installedWith[D, P]) kind() Store { return in.store.(Store) }

func (in *installedWith[D, P]) defined() Installation {
	if d := in.definition.Load(); d != nil {
		return P(d)
	}
	return nil
}

func (in *installedWith[D, P]) take(x Definition, why *unloaded) bool {
	d, _ := x.(P)
	moved := in.fileThere(d != nil || why != nil)
	return in.fromFileWith.take(x, why) || moved
}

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

func (g *graph) keptIn(s fileStore, name string) definedByFile {
	o, _ := g.exists.At(s.key(name)).(definedByFile)
	return o
}

func (g *graph) fromFileAt(s fileStore, name string) definedByFile {
	if o := g.keptIn(s, name); o != nil && hasFile(o) {
		return o
	}
	return nil
}

func (g *graph) at(s Store, name string) needsTrust {
	o, _ := g.fromFileAt(s, name).(needsTrust)
	return o
}

func (g *graph) installedOwner(name string) needsTrust {
	for _, s := range stores {
		if o := g.at(s, name); o != nil && s.sharesNames() {
			return o
		}
	}
	return nil
}

func (g *graph) owner(name string) (needsTrust, error) {
	if o := g.installedOwner(name); o != nil {
		return o, nil
	}
	return nil, fmt.Errorf("nothing named %q is installed", name)
}

func (g *graph) installation(name string) (needsTrust, Installation, error) {
	o, err := g.owner(name)
	if err != nil {
		return nil, nil, err
	}
	x := o.defined()
	if x == nil {
		return nil, nil, o.fromFile().notLoading(false).Err()
	}
	return o, x, nil
}

func (g *graph) installationIn(s Store, name string) (needsTrust, Installation, error) {
	if o := g.at(s, name); o != nil {
		if x := o.defined(); x != nil {
			return o, x, nil
		}
		if b := brokenOf(o); b != nil {
			return nil, nil, *b
		}
	}
	return nil, nil, g.missing(s, name)
}

func (g *graph) missing(s fileStore, name string) error {
	var have []string
	for _, o := range installed[definedByFile](g) {
		if o.fromFile().store == s && o.says() != nil {
			have = append(have, o.Name())
		}
	}
	return s.missing(g.app, name, have)
}
