package engine

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type UserDefined interface {
	statustree.UserDefined
	fromAFile
	installed() *Installed
	defined() Installation
	take(x Installation, why *unloaded) bool
}

type Installed struct {
	g        *graph
	store    Store
	name     string
	unloaded atomic.Pointer[unloaded]
	trusted  atomic.Pointer[trust.Record]
	template atomic.Pointer[installs.Record]
	fileGone atomic.Pointer[time.Time]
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

func (in *Installed) joined(g *graph) { in.g = g }

func (in *Installed) notLoading(defined bool) *problem.Problem {
	if u := in.unloaded.Load(); u != nil {
		return &problem.Problem{What: said.T("doesn't load: ", u.why), Severity: problem.Error}
	}
	if !defined {
		return &problem.Problem{What: said.T("isn't installed"), Fix: in.store.installFix(in.name), Severity: problem.Error}
	}
	return nil
}

func takeInto[D any](in *Installed, at *atomic.Pointer[D], d *D, why *unloaded) bool {
	moved := in.fileThere(d != nil || why != nil)
	was := at.Load()
	if same(was, d) && same(in.unloaded.Load(), why) {
		return moved
	}
	if d == nil {
		in.unloaded.Store(why)
		at.Store(nil)
	} else {
		at.Store(d)
		in.unloaded.Store(nil)
	}
	return true
}

func same(a, b any) bool { return reflect.DeepEqual(a, b) }

func hasFile(o UserDefined) bool { return o.defined() != nil || o.installed().unloaded.Load() != nil }

func asRead(o UserDefined) any {
	if x := o.defined(); x != nil {
		return x
	}
	return o.installed().unloaded.Load()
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

func (g *graph) keepSaved() {
	g.mu.Lock()
	keys := slices.Sorted(maps.Keys(g.things))
	g.mu.Unlock()
	for _, key := range keys {
		for _, s := range stores {
			if name, ok := strings.CutPrefix(key, s.key("")); ok {
				keep(g, s.node(g, name))
			}
		}
	}
}

type keepsLogs interface {
	forgotten(g *graph) error
}

func (g *graph) forget(s Store, name string) (effect, error) {
	gone := changed()
	var errs []error
	for _, n := range allKept[UserDefined](g) {
		if n.Key() != s.key(name) {
			continue
		}
		if logs, ok := n.(keepsLogs); ok {
			errs = append(errs, logs.forgotten(g))
		}
		dropped, err := (&secretsDropped{Keys: secretKeysOf(n)}).apply(g)
		gone, errs = gone.and(dropped), append(errs, err)
		g.mu.Lock()
		g.drop(n.Key())
		g.mu.Unlock()
		gone.nodes = append(gone.nodes, n)
	}
	return gone, errors.Join(errs...)
}

func secretKeysOf(o UserDefined) []string {
	s, name := o.installed().store, o.Name()
	var declared []string
	if x := o.defined(); x != nil {
		for _, sec := range x.secrets() {
			declared = append(declared, sec.Name)
		}
	}
	if rec := o.installed().trusted.Load(); rec != nil {
		declared = append(declared, rec.Secrets()...)
	}
	keys := s.ownSecrets(name)
	for _, sec := range declared {
		keys = append(keys, SecretKey(s.secretPrefix(), name, sec))
	}
	return keys
}

func (g *graph) keptIn(s Store, name string) UserDefined {
	g.mu.Lock()
	defer g.mu.Unlock()
	o, _ := g.kept[s.key(name)].(UserDefined)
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
	x, err := g.app.find(s, name)
	if err != nil {
		return nil, nil, err
	}
	return g.at(s, name), x, nil
}
