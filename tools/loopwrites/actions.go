package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

var runsAHook = []string{"Hook", "Reporter"}

var loopWrites = []string{"submit", "take", "apply", "applied"}

type action struct {
	expr ast.Expr
	name string
}

type actions struct {
	p        *packages.Package
	decls    map[*types.Func]*ast.FuncDecl
	held     map[*types.Var][]ast.Expr
	question *types.Interface
	seen     map[ast.Node]bool
	found    []string
}

func actionWrites(p *packages.Package) []string {
	a := &actions{p: p, decls: map[*types.Func]*ast.FuncDecl{}, held: map[*types.Var][]ast.Expr{}}
	if q := p.Types.Scope().Lookup("question"); q != nil {
		a.question, _ = q.Type().Underlying().(*types.Interface)
	}
	var files []*ast.File
	for _, f := range p.Syntax {
		if strings.HasSuffix(p.Fset.Position(f.Pos()).Filename, "_test.go") {
			continue
		}
		files = append(files, f)
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				a.decls[p.TypesInfo.Defs[fn.Name].(*types.Func)] = fn
			}
		}
	}
	for _, init := range p.TypesInfo.InitOrder {
		for _, v := range init.Lhs {
			if _, isFunc := v.Type().Underlying().(*types.Signature); isFunc {
				a.held[v] = append(a.held[v], init.Rhs)
			}
		}
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			for _, act := range a.actionsMadeAt(n) {
				a.seen = map[ast.Node]bool{}
				a.walk(act.expr, act.name)
			}
			return true
		})
	}
	return a.found
}

func (a *actions) actionsMadeAt(n ast.Node) []action {
	var out []action
	switch n := n.(type) {
	case *ast.CallExpr:
		sig, ok := a.p.TypesInfo.TypeOf(n.Fun).(*types.Signature)
		if !ok || sig.Results().Len() != 1 || !a.runsAHook(sig.Results().At(0).Type()) {
			return nil
		}
		name := a.p.Fset.Position(n.Pos()).String()
		if said := a.saidIn(n.Args); said != "" {
			name = said
		}
		for _, arg := range n.Args {
			if a.isFunc(arg) {
				out = append(out, action{arg, name})
			}
		}
	case *ast.CompositeLit:
		if t := a.p.TypesInfo.TypeOf(n); t == nil || !a.runsAHook(types.NewPointer(t)) {
			return nil
		}
		for _, el := range n.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok && a.isFunc(kv.Value) {
				out = append(out, action{kv.Value, a.p.Fset.Position(n.Pos()).String()})
			}
		}
	}
	return out
}

func (a *actions) saidIn(args []ast.Expr) (said string) {
	for _, arg := range args {
		if a.isFunc(arg) {
			continue
		}
		ast.Inspect(arg, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if tv := a.p.TypesInfo.Types[e]; ok && said == "" && tv.Value != nil && tv.Value.Kind() == constant.String {
				said = constant.StringVal(tv.Value)
			}
			return said == ""
		})
	}
	return said
}

func (a *actions) isFunc(e ast.Expr) bool {
	t := a.p.TypesInfo.TypeOf(e)
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Signature)
	return ok
}

func (a *actions) runsAHook(t types.Type) bool {
	p, ok := t.(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := p.Elem().(*types.Named)
	return ok && named.Obj().Pkg() == a.p.Types && slices.Contains(runsAHook, named.Obj().Name())
}

func (a *actions) walk(n ast.Node, name string) {
	if n == nil || a.seen[n] {
		return
	}
	a.seen[n] = true
	if e, ok := n.(ast.Expr); ok {
		if call, made := e.(*ast.CallExpr); made {
			for _, arg := range call.Args {
				if a.isFunc(arg) {
					a.walk(arg, name)
				}
			}
		}
		if _, lit := e.(*ast.FuncLit); !lit {
			for _, fn := range a.funcsOf(calledIdent(e)) {
				a.walk(fn.Body, name)
			}
			return
		}
	}
	ast.Inspect(n, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		id := calledIdent(call.Fun)
		if v, ok := a.p.TypesInfo.Uses[id].(*types.Var); ok {
			for _, held := range a.held[v] {
				a.walk(held, name)
			}
		}
		f, _ := a.p.TypesInfo.Uses[id].(*types.Func)
		if f == nil {
			return true
		}
		if entry, writes := a.toTheLoop(f.Origin(), call); entry {
			if writes {
				a.found = append(a.found, fmt.Sprintf("%s: the action of %s changes memory around its submit: it calls %s", a.p.Fset.Position(call.Pos()), name, f.Name()))
			}
			return true
		}
		for _, fn := range a.funcsOf(id) {
			if fn.Name.Name != "apply" {
				a.walk(fn.Body, name)
			}
		}
		return true
	})
}

func (a *actions) toTheLoop(f *types.Func, call *ast.CallExpr) (entry, writes bool) {
	recv := recvType(f)
	switch {
	case recv != nil && a.typeName(recv) == "App" && f.Name() == "change":
		return true, true
	case recv != nil && a.typeName(recv) == "loop" && f.Name() == "answer":
		return true, !a.asks(call.Args[1])
	case recv != nil && a.typeName(recv) == "loop":
		return slices.Contains(loopWrites, f.Name()), true
	case recv == nil && f.Pkg() == a.p.Types && f.Name() == "requested":
		return true, !a.asks(call.Args[2])
	case recv == nil && f.Pkg() == a.p.Types && f.Name() == "answered":
		return true, !a.asks(call.Args[1])
	}
	return false, false
}

func (a *actions) typeName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if named, ok := t.(*types.Named); ok && named.Obj().Pkg() == a.p.Types {
		return named.Obj().Name()
	}
	return ""
}

func (a *actions) asks(arg ast.Expr) bool {
	t := a.p.TypesInfo.TypeOf(arg)
	return a.question != nil && t != nil && types.Implements(t, a.question)
}

func (a *actions) funcsOf(id *ast.Ident) []*ast.FuncDecl {
	if id == nil {
		return nil
	}
	f, ok := a.p.TypesInfo.Uses[id].(*types.Func)
	if !ok {
		return nil
	}
	if fn := a.decls[f.Origin()]; fn != nil {
		return []*ast.FuncDecl{fn}
	}
	i, ok := types.Unalias(recvTypeOr(f)).Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var out []*ast.FuncDecl
	for g, fn := range a.decls {
		if r := recvType(g); r != nil && g.Name() == f.Name() && (types.Implements(r, i) || types.Implements(types.NewPointer(r), i)) {
			out = append(out, fn)
		}
	}
	return out
}
