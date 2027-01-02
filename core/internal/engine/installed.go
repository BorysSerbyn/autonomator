package engine

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type definedByFile interface {
	takesWhatsItsOwn
	statustree.UserDefined
	hasAFile
	present() bool
	fromFile() *FromFile
	says() Definition
	take(w looper.Write, x Definition, why *unloaded)
}

type savedFromFile interface {
	definedByFile
	savedThing
	dropLogs(looper.Write) error
}

type needsTrust interface {
	savedFromFile
	installed() *Installed
	kind() Store
	defined() Installation
}

type FromFile struct {
	tending
	ownFile
	store    fileStore
	name     string
	unloaded looper.Value[unloaded]
}

type fromFileWith[D any, P interface {
	*D
	Definition
}] struct {
	FromFile
	definition looper.Value[D]
}

type unloaded struct {
	path     string
	why      said.Text
	source   string
	contents string
}

func (f *FromFile) Name() string              { return f.name }
func (f *FromFile) fromFile() *FromFile       { return f }
func (*FromFile) DefinedByAFile()             {}
func (*FromFile) dropLogs(looper.Write) error { return nil }

func (f *FromFile) notLoading(defined bool) *problem.Problem {
	return f.notLoadingAs(f.unloaded.Load(), defined)
}

func (f *FromFile) notLoadingAs(u *unloaded, defined bool) *problem.Problem {
	if u != nil {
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

func (f *fromFileWith[D, P]) take(w looper.Write, x Definition, why *unloaded) {
	d, _ := x.(P)
	if evaluating.Same(f.definition.Load(), (*D)(d)) && evaluating.Same(f.unloaded.Load(), why) {
		return
	}
	if d == nil {
		f.unloaded.Store(w, why)
		f.definition.Store(w, nil)
	} else {
		f.definition.Store(w, d)
		f.unloaded.Store(w, nil)
	}
}

func hasFile(o definedByFile) bool { return o.says() != nil || o.fromFile().unloaded.Load() != nil }

type Installed struct {
	trusted  looper.Value[trust.Record]
	template looper.Value[installs.Record]
	fileGone looper.Value[time.Time]
}

type installedWith[D any, P interface {
	*D
	Installation
}] struct {
	fromFileWith[D, P]
	Installed
	file *evaluating.Output[fileSays[D]]
}

type fileSays[D any] struct {
	def            *D
	unusable       *problem.Problem
	untrusted      bool
	changes        []string
	unread         bool
	neverInstalled bool
}

func (in *Installed) installed() *Installed { return in }

func (in *installedWith[D, P]) kind() Store { return in.store.(Store) }

func (in *installedWith[D, P]) defined() Installation {
	if d := in.definition.Load(); d != nil {
		return P(d)
	}
	return nil
}

func (in *installedWith[D, P]) take(w looper.Write, x Definition, why *unloaded) {
	d, _ := x.(P)
	if in.fileGone.Load() != nil && (d != nil || why != nil) {
		in.cameBackAs(w, d)
	}
	in.fileThere(w, d != nil || why != nil)
	in.fromFileWith.take(w, x, why)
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

func (in *Installed) keep(w looper.Write, v savedInstallation) {
	in.trusted.Store(w, v.Trust)
	in.template.Store(w, v.Template)
	in.fileGone.Store(w, v.FileGone)
}

func (in *Installed) goneBefore(t time.Time) bool {
	at := in.fileGone.Load()
	return at != nil && at.Before(t)
}

func (in *Installed) fileThere(w looper.Write, there bool) {
	switch {
	case there:
		in.fileGone.Store(w, nil)
	case in.fileGone.Load() == nil:
		in.fileGone.Store(w, new(time.Now()))
	}
}

func (in *Installed) addedByPage() string {
	if rec := in.template.Load(); rec != nil {
		return rec.Page
	}
	return ""
}

func (in *installedWith[D, P]) cameBackAs(w looper.Write, d P) {
	if in.addedByPage() == "" || d != nil && in.template.Load().Installed == contentsOf(d) {
		return
	}
	mine := *in.template.Load()
	mine.Page = ""
	in.template.Store(w, &mine)
}

func itself(o savedThing, going bool) desired.Says {
	if going || o.saved() != nil {
		return desired.Says{Implies: []string{o.Key()}}
	}
	return desired.Says{}
}

func (g *graph) keptIn(s fileStore, name string) definedByFile {
	o, _ := g.thingAt(s.key(name)).(definedByFile)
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
	for o := range installed[definedByFile](g) {
		if o.fromFile().store == s && o.says() != nil {
			have = append(have, o.Name())
		}
	}
	return s.missing(g.app, name, have)
}
