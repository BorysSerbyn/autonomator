package main

import (
	"go/types"
	"maps"
	"slices"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

const question = "Implies"

type engineCode struct {
	p         *ssa.Package
	impls     []*ssa.Function
	functions []*ssa.Function
}

func programOf(all []*packages.Package, engine *packages.Package) *engineCode {
	prog, pkgs := ssautil.Packages(all, 0)
	prog.Build()
	c := &engineCode{}
	for i, p := range all {
		if p == engine {
			c.p = pkgs[i]
		}
	}
	c.functions = slices.SortedFunc(maps.Keys(ssautil.AllFunctions(prog)), func(a, b *ssa.Function) int { return int(a.Pos()) - int(b.Pos()) })
	for _, f := range c.functions {
		if f.Signature.Recv() != nil && f.Synthetic == "" {
			c.impls = append(c.impls, f)
		}
	}
	return c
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

func writerName(f *ssa.Function) string {
	if r := f.Signature.Recv(); r != nil {
		return namedOf(pointee(r.Type())) + "." + f.Name()
	}
	return f.Name()
}

func pointee(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return types.Unalias(p.Elem())
	}
	return t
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
