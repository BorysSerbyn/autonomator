package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

var handedOver = []string{"Change", "Job"}

const whatMoved = "Moved"

const givenToARun = "runContext"

const automationsNode, makesItsHook = "automation", "automates"

var (
	changeMemory = map[string][]string{"Loop": {"Write", "WriteAndFollow"}, "graph": {"apply", "applyFor", "applies", "appliesAndSettles"}, "App": {"change"}}
	askTheDaemon = []string{"requested", "answered"}
)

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
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil && !keepsItsOwnRecord(fn) {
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
		for _, d := range f.Decls {
			ast.Inspect(d, func(n ast.Node) bool {
				in, _ := d.(*ast.FuncDecl)
				switch n := n.(type) {
				case *ast.FuncDecl:
					if keepsItsOwnRecord(n) {
						return false
					}
					if a.isAction(p.TypesInfo.TypeOf(n.Name)) && n.Body != nil {
						a.start(n.Body, in)
					}
				case *ast.FuncLit:
					if a.isAction(p.TypesInfo.TypeOf(n)) {
						a.start(n.Body, in)
					}
				}
				return true
			})
		}
	}
	return a.found
}

func keepsItsOwnRecord(fn *ast.FuncDecl) bool {
	return funcName(fn) == automationsNode+"."+makesItsHook
}

func (a *actions) start(body ast.Node, in *ast.FuncDecl) {
	name := "a variable"
	if in != nil {
		name = funcName(in)
	}
	a.seen = map[ast.Node]bool{}
	a.walk(body, name)
}

func (a *actions) isAction(t types.Type) bool {
	sig, ok := t.(*types.Signature)
	if !ok {
		return false
	}
	for v := range sig.Results().Variables() {
		if slices.Contains(handedOver, a.typeName(v.Type())) {
			return true
		}
	}
	for v := range sig.Params().Variables() {
		if a.typeName(v.Type()) == givenToARun || namedOf(v.Type()) == whatMoved {
			return true
		}
	}
	return false
}

func (a *actions) walk(n ast.Node, name string) {
	if a.seen[n] {
		return
	}
	a.seen[n] = true
	asking := map[*ast.Ident]bool{}
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return !a.isAction(a.p.TypesInfo.TypeOf(n))
		case *ast.CallExpr:
			called := calledIdent(n.Fun)
			asking[called] = slices.ContainsFunc(n.Args, a.asks)
		case *ast.Ident:
			switch used := a.p.TypesInfo.Uses[n].(type) {
			case *types.Var:
				for _, held := range a.held[used] {
					a.walk(held, name)
				}
			case *types.Func:
				switch {
				case a.asksTheDaemon(used.Origin()) && asking[n]:
				case a.asksTheDaemon(used.Origin()) || a.changesMemory(used.Origin()):
					a.found = append(a.found, fmt.Sprintf("%s: an action of %s changes memory itself, by %s", a.p.Fset.Position(n.Pos()), name, used.Name()))
				case used.Name() != "apply":
					for _, fn := range a.funcsOf(n) {
						a.walk(fn.Body, name)
					}
				}
			}
		}
		return true
	})
}

func (a *actions) changesMemory(f *types.Func) bool {
	recv := recvType(f)
	return recv != nil && slices.Contains(changeMemory[a.typeName(recv)], f.Name())
}

func (a *actions) asksTheDaemon(f *types.Func) bool {
	return recvType(f) == nil && f.Pkg() == a.p.Types && slices.Contains(askTheDaemon, f.Name())
}

func (a *actions) typeName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if named, ok := t.(*types.Named); ok && (named.Obj().Pkg() == a.p.Types || named.Obj().Pkg() != nil && strings.HasSuffix(named.Obj().Pkg().Path(), looper)) {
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
