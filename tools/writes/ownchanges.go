package main

import (
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const ownChange, question = "ownChange", "Implies"

type origin int

const elsewhere origin = -1

type origins map[origin]bool

func (o origins) add(more origins) { maps.Copy(o, more) }

type landing struct {
	on    origins
	at    token.Pos
	field string
}

type engineCode struct {
	interim   []string
	p         *ssa.Package
	node      *types.Interface
	held      map[*types.TypeName]bool
	impls     []*ssa.Function
	summaries map[*ssa.Function][]landing
	results   map[*ssa.Function]origins
	tracing   map[ssa.Value]bool
	functions []*ssa.Function
}

func programOf(all []*packages.Package, engine *packages.Package, interim []string) *engineCode {
	prog, pkgs := ssautil.Packages(all, 0)
	prog.Build()
	c := &engineCode{interim: interim, node: nodeInterface(engine.Types), summaries: map[*ssa.Function][]landing{}, results: map[*ssa.Function]origins{}, tracing: map[ssa.Value]bool{}}
	for i, p := range all {
		if p == engine {
			c.p = pkgs[i]
		}
	}
	c.held = heldByNodes(engine.Types, c.node)
	c.functions = slices.SortedFunc(maps.Keys(ssautil.AllFunctions(prog)), func(a, b *ssa.Function) int { return int(a.Pos()) - int(b.Pos()) })
	for _, f := range c.functions {
		if f.Signature.Recv() != nil && f.Synthetic == "" {
			c.impls = append(c.impls, f)
		}
	}
	return c
}

func (c *engineCode) writesBeyondItsThing() (found []string) {
	for _, f := range c.functions {
		if f.Pkg != c.p && (f.Origin() == nil || f.Origin().Pkg != c.p) || strings.HasSuffix(f.Prog.Fset.Position(f.Pos()).Filename, "_test.go") {
			continue
		}
		for _, b := range f.Blocks {
			for _, in := range b.Instrs {
				made, ok := in.(*ssa.ChangeType)
				if !ok || namedOf(made.X.Type()) == namedOf(made.Type()) {
					continue
				}
				if namedOf(made.Type()) == ownChange && !isOfTheApp(made.Type()) {
					found = append(found, c.beyondItsThing(f.Prog.Fset, made)...)
				}
			}
		}
	}
	return found
}

func (c *engineCode) beyondItsThing(fset *token.FileSet, made *ssa.ChangeType) []string {
	change := functionOf(made.X)
	if change == nil {
		if _, isNil := made.X.(*ssa.Const); isNil {
			return nil
		}
		return []string{fmt.Sprintf("%s: a change of its own thing that can't be followed: write it where it's handed over", fset.Position(madeAt(made)))}
	}
	var out []string
	for _, w := range c.writes(change) {
		if w.on[elsewhere] {
			out = append(out, fmt.Sprintf("%s: a change of its own thing writes %s of something else", fset.Position(w.at), w.field))
		}
	}
	return out
}

func isOfTheApp(change types.Type) bool {
	of := types.Unalias(change).(*types.Named).TypeArgs()
	if of.Len() == 0 {
		return false
	}
	p, isPointer := of.At(0).(*types.Pointer)
	return isPointer && namedOf(p.Elem()) == appsNode
}

func madeAt(made *ssa.ChangeType) token.Pos {
	for _, at := range []token.Pos{made.Pos(), made.X.Pos()} {
		if at.IsValid() {
			return at
		}
	}
	return made.Parent().Pos()
}

func namedOf(t types.Type) string {
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return n.Obj().Name()
	}
	return ""
}

func functionOf(v ssa.Value) *ssa.Function {
	switch v := v.(type) {
	case *ssa.Function:
		return v
	case *ssa.MakeClosure:
		return v.Fn.(*ssa.Function)
	}
	return nil
}

func (c *engineCode) writes(f *ssa.Function) []landing {
	if done, ok := c.summaries[f]; ok {
		return done
	}
	c.summaries[f] = nil
	if excused(&function{name: writerName(f)}, c.interim) {
		return nil
	}
	var out []landing
	for _, b := range f.Blocks {
		for _, in := range b.Instrs {
			switch in := in.(type) {
			case *ssa.Store:
				out = c.landed(out, in.Addr, in.Pos())
			case *ssa.MapUpdate:
				out = c.landed(out, in.Map, in.Pos())
			case *ssa.MakeClosure:
				out = append(out, c.nested(in)...)
			case ssa.CallInstruction:
				out = append(out, c.called(in.Common(), in.Pos())...)
			}
		}
	}
	c.summaries[f] = out
	return out
}

func writerName(f *ssa.Function) string {
	if r := f.Signature.Recv(); r != nil {
		return namedOf(pointee(r.Type())) + "." + f.Name()
	}
	return f.Name()
}

func (c *engineCode) nested(made *ssa.MakeClosure) []landing {
	inner := made.Fn.(*ssa.Function)
	var out []landing
	for _, w := range c.writes(inner) {
		if !w.on[elsewhere] {
			continue
		}
		on := origins{}
		for _, bound := range made.Bindings {
			on.add(c.from(bound))
		}
		out = append(out, landing{on, w.at, w.field})
	}
	return out
}

func (c *engineCode) landed(out []landing, target ssa.Value, at token.Pos) []landing {
	field, held := c.fieldAt(target)
	if !held || cellOf(target) != nil {
		return out
	}
	if on := c.from(target); len(on) > 0 {
		out = append(out, landing{on, at, field})
	}
	return out
}

func (c *engineCode) fieldAt(v ssa.Value) (field string, held bool) {
	for {
		switch x := v.(type) {
		case *ssa.FieldAddr:
			t := x.X.Type().Underlying().(*types.Pointer).Elem()
			if n, ok := types.Unalias(t).(*types.Named); ok && c.held[n.Obj()] {
				return n.Obj().Name() + "." + t.Underlying().(*types.Struct).Field(x.Field).Name(), true
			}
			v = x.X
		case *ssa.IndexAddr:
			v = x.X
		case *ssa.UnOp:
			v = x.X
		case *ssa.Parameter:
			if isValue(pointee(x.Type())) {
				return x.Name(), true
			}
			return "", false
		default:
			return "", false
		}
	}
}

func pointee(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return types.Unalias(p.Elem())
	}
	return t
}

func (c *engineCode) called(call *ssa.CallCommon, at token.Pos) []landing {
	if b, ok := call.Value.(*ssa.Builtin); ok {
		if b.Name() == "delete" || b.Name() == "clear" || b.Name() == "copy" {
			return c.landed(nil, call.Args[0], at)
		}
		return nil
	}
	if f := call.StaticCallee(); f != nil && isAtomicWrite(f) {
		return c.landed(nil, call.Args[0], at)
	}
	var out []landing
	for _, f := range c.callees(call) {
		for _, w := range c.writes(f) {
			on := c.mapped(w.on, call)
			if len(on) == 0 {
				continue
			}
			field := w.field
			for o := range w.on {
				if o >= 0 && int(o) < len(argsOf(call)) {
					if passed, held := c.fieldAt(argsOf(call)[o]); held {
						field = passed
					}
				}
			}
			out = append(out, landing{on, at, field})
		}
	}
	return out
}

func isAtomicWrite(f *ssa.Function) bool {
	if f.Origin() != nil {
		f = f.Origin()
	}
	return f.Pkg != nil && f.Pkg.Pkg.Path() == "sync/atomic" && f.Signature.Recv() != nil && slices.Contains(atomicWrites, f.Name()) ||
		f.Object() != nil && f.Object().Pkg() != nil && f.Object().Pkg().Path() == "sync/atomic" && slices.Contains(atomicWrites, f.Name())
}

func argsOf(call *ssa.CallCommon) []ssa.Value {
	if call.IsInvoke() {
		return append([]ssa.Value{call.Value}, call.Args...)
	}
	return call.Args
}

func (c *engineCode) mapped(on origins, call *ssa.CallCommon) origins {
	out, args := origins{}, argsOf(call)
	for o := range on {
		switch {
		case o >= 0 && int(o) < len(args):
			out.add(c.from(args[o]))
		case o == elsewhere:
			if made, ok := call.Value.(*ssa.MakeClosure); ok {
				for _, bound := range made.Bindings {
					out.add(c.from(bound))
				}
				continue
			}
			out[elsewhere] = true
		}
	}
	return out
}

func (c *engineCode) callees(call *ssa.CallCommon) []*ssa.Function {
	if f := call.StaticCallee(); f != nil {
		if len(f.Blocks) == 0 && f.Origin() != nil {
			f = f.Origin()
		}
		return []*ssa.Function{f}
	}
	if !call.IsInvoke() || call.Method.Name() == question {
		return nil
	}
	i, ok := call.Value.Type().Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var out []*ssa.Function
	for _, f := range c.impls {
		if f.Name() == call.Method.Name() && types.Implements(f.Signature.Recv().Type(), i) {
			out = append(out, f)
		}
	}
	return out
}

func (c *engineCode) from(v ssa.Value) origins {
	out := origins{}
	if v == nil || c.tracing[v] {
		return out
	}
	if _, plain := v.Type().Underlying().(*types.Basic); plain {
		return out
	}
	c.tracing[v] = true
	defer delete(c.tracing, v)
	if p, ok := v.(*ssa.Parameter); ok {
		out[origin(slices.Index(p.Parent().Params, p))] = true
		return out
	}
	through := func(vs ...ssa.Value) {
		for _, x := range vs {
			out.add(c.from(x))
		}
	}
	switch x := v.(type) {
	case *ssa.FreeVar, *ssa.Global:
		out[elsewhere] = true
	case *ssa.FieldAddr:
		through(x.X)
	case *ssa.IndexAddr:
		through(x.X)
	case *ssa.Field:
		through(x.X)
	case *ssa.Index:
		through(x.X)
	case *ssa.Lookup:
		through(x.X)
	case *ssa.Slice:
		through(x.X)
	case *ssa.ChangeType:
		through(x.X)
		return out
	case *ssa.ChangeInterface:
		through(x.X)
		return out
	case *ssa.MakeInterface:
		through(x.X)
		return out
	case *ssa.TypeAssert:
		through(x.X)
		return out
	case *ssa.Convert:
		through(x.X)
	case *ssa.MultiConvert:
		through(x.X)
	case *ssa.Extract:
		through(x.Tuple)
		if t, ok := x.Tuple.(*ssa.TypeAssert); ok && x.Index == 0 {
			return c.from(t.X)
		}
	case *ssa.Next:
		through(x.Iter)
	case *ssa.Range:
		through(x.X)
	case *ssa.Phi:
		through(x.Edges...)
		return out
	case *ssa.UnOp:
		if x.Op == token.MUL {
			if cell := cellOf(x.X); cell != nil {
				through(storedIn(cell)...)
				if cell == x.X {
					return out
				}
				break
			}
		}
		through(x.X)
	case *ssa.Call:
		out.add(c.returned(&x.Call))
	}
	if len(out) > 0 && c.anotherThing(v.Type()) {
		return origins{elsewhere: true}
	}
	return out
}

func (c *engineCode) returned(call *ssa.CallCommon) origins {
	out := origins{}
	fs := c.callees(call)
	for _, f := range fs {
		if len(f.Blocks) == 0 {
			fs = nil
			break
		}
		out.add(c.mapped(c.resultOf(f), call))
	}
	if len(fs) == 0 {
		for _, arg := range argsOf(call) {
			out.add(c.from(arg))
		}
	}
	return out
}

func (c *engineCode) resultOf(f *ssa.Function) origins {
	if done, ok := c.results[f]; ok {
		return done
	}
	c.results[f] = origins{}
	out := origins{}
	for _, b := range f.Blocks {
		if len(b.Instrs) == 0 {
			continue
		}
		if r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return); ok {
			for _, v := range r.Results {
				out.add(c.from(v))
			}
		}
	}
	c.results[f] = out
	return out
}

func (c *engineCode) anotherThing(t types.Type) bool {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		if n, ok := types.Unalias(p.Elem()).(*types.Named); ok && n.Obj().Pkg() == c.p.Pkg && slices.Contains(machinery, n.Obj().Name()) {
			return true
		}
	}
	if _, ok := t.(*types.Tuple); ok {
		return false
	}
	return types.Implements(t, c.node)
}

func cellOf(addr ssa.Value) *ssa.Alloc {
	for {
		switch x := addr.(type) {
		case *ssa.Alloc:
			return x
		case *ssa.FieldAddr:
			addr = x.X
		case *ssa.IndexAddr:
			addr = x.X
		default:
			return nil
		}
	}
}

func storedIn(cell *ssa.Alloc) []ssa.Value {
	var out []ssa.Value
	for _, b := range cell.Parent().Blocks {
		for _, in := range b.Instrs {
			if s, ok := in.(*ssa.Store); ok && cellOf(s.Addr) == cell {
				out = append(out, s.Val)
			}
		}
	}
	return out
}

func heldByNodes(engine *types.Package, node *types.Interface) map[*types.TypeName]bool {
	held := map[*types.TypeName]bool{}
	var hold func(t types.Type)
	hold = func(t types.Type) {
		switch x := types.Unalias(t).(type) {
		case *types.Pointer:
			hold(x.Elem())
		case *types.Slice:
			hold(x.Elem())
		case *types.Array:
			hold(x.Elem())
		case *types.Map:
			hold(x.Elem())
		case *types.Named:
			if n := x.Obj(); held[n] || n.Pkg() == nil || n.Pkg() == engine && slices.Contains(machinery, n.Name()) {
				return
			}
			for arg := range x.TypeArgs().Types() {
				hold(arg)
			}
			if st, ok := x.Underlying().(*types.Struct); ok && !isValue(x) && strings.Contains(x.Obj().Pkg().Path(), "/core/internal/") {
				held[x.Obj()] = true
				for f := range st.Fields() {
					hold(f.Type())
				}
			}
		}
	}
	for _, name := range engine.Scope().Names() {
		if tn, ok := engine.Scope().Lookup(name).(*types.TypeName); ok && !tn.IsAlias() {
			if t := tn.Type(); types.Implements(t, node) || types.Implements(types.NewPointer(t), node) {
				hold(t)
			}
		}
	}
	return held
}
