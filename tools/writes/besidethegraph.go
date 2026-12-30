package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

type remembered struct {
	name string
	at   token.Position
	is   string
}

func (r remembered) String() string {
	return fmt.Sprintf("%s: %s %s, beside the graph", r.at, r.name, r.is)
}

func besideTheGraph(all []*packages.Package, engine *packages.Package) []remembered {
	return slices.Concat(changedForTheWholeProgram(all), lockedInTheEngine(engine))
}

func changedForTheWholeProgram(all []*packages.Package) (found []remembered) {
	add := func(v *types.Var, at token.Position, is string) {
		if v != nil && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() && ownPackage(v.Pkg(), all) {
			found = append(found, remembered{v.Pkg().Name() + "." + v.Name(), at, is})
		}
	}
	for _, p := range all {
		for _, name := range p.Types.Scope().Names() {
			if v, ok := p.Types.Scope().Lookup(name).(*types.Var); ok && locks(v.Type(), all) {
				add(v, p.Fset.Position(v.Pos()), "can change while the app runs")
			}
		}
		for _, f := range p.Syntax {
			for _, d := range f.Decls {
				switch d := d.(type) {
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						if s, ok := spec.(*ast.ValueSpec); ok && len(s.Names) == len(s.Values) {
							for i, is := range s.Values {
								if v, _ := p.TypesInfo.Defs[s.Names[i]].(*types.Var); worksOutOnce(p, is) {
									add(v, p.Fset.Position(s.Pos()), "keeps what it first worked out")
								}
							}
						}
					}
				case *ast.FuncDecl:
					if d.Body == nil || d.Recv == nil && d.Name.Name == "init" {
						continue
					}
					ast.Inspect(d.Body, func(n ast.Node) bool {
						for _, e := range changedBy(p, n) {
							add(variable(p, e), p.Fset.Position(n.Pos()), "is changed while the app runs")
						}
						return true
					})
				}
			}
		}
	}
	return found
}

func ownPackage(is *types.Package, all []*packages.Package) bool {
	return slices.ContainsFunc(all, func(p *packages.Package) bool { return p.PkgPath == is.Path() })
}

func changedBy(p *packages.Package, n ast.Node) []ast.Expr {
	switch n := n.(type) {
	case *ast.AssignStmt:
		return n.Lhs
	case *ast.IncDecStmt:
		return []ast.Expr{n.X}
	case *ast.CallExpr:
		if id, ok := n.Fun.(*ast.Ident); ok && len(n.Args) > 0 {
			if b, ok := p.TypesInfo.Uses[id].(*types.Builtin); ok && slices.Contains([]string{"delete", "clear", "copy"}, b.Name()) {
				return n.Args[:1]
			}
		}
	}
	return nil
}

func variable(p *packages.Package, e ast.Expr) *types.Var {
	for {
		switch x := e.(type) {
		case *ast.SelectorExpr:
			if v, ok := p.TypesInfo.Uses[x.Sel].(*types.Var); ok && !v.IsField() {
				return v
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.Ident:
			v, _ := p.TypesInfo.Uses[x].(*types.Var)
			return v
		default:
			return nil
		}
	}
}

func worksOutOnce(p *packages.Package, e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	f, ok := p.TypesInfo.Uses[calledIdent(call.Fun)].(*types.Func)
	return ok && isIn(f, "sync") && strings.HasPrefix(f.Name(), "Once")
}

func locks(t types.Type, all []*packages.Package) bool {
	switch x := types.Unalias(t).(type) {
	case *types.Pointer:
		return locks(x.Elem(), all)
	case *types.Struct:
		for f := range x.Fields() {
			if locks(f.Type(), all) {
				return true
			}
		}
	case *types.Named:
		if isShared(x) {
			return true
		}
		if s, ok := x.Underlying().(*types.Struct); ok && x.Obj().Pkg() != nil && ownPackage(x.Obj().Pkg(), all) {
			return locks(s, all)
		}
	}
	return false
}

func isShared(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return false
	}
	return slices.Contains([]string{"sync", "sync/atomic", "golang.org/x/sync/singleflight"}, named.Obj().Pkg().Path())
}

var saidOnce = []string{"Once", "WaitGroup"}

func lockedInTheEngine(p *packages.Package) (found []remembered) {
	for _, name := range p.Types.Scope().Names() {
		t, ok := p.Types.Scope().Lookup(name).(*types.TypeName)
		if !ok || t.IsAlias() || slices.Contains(machinery, name) || slices.Contains(values, name) {
			continue
		}
		s, ok := t.Type().Underlying().(*types.Struct)
		if !ok {
			continue
		}
		for f := range s.Fields() {
			if isShared(f.Type()) && !slices.Contains(saidOnce, namedOf(f.Type())) {
				found = append(found, remembered{name + "." + f.Name(), p.Fset.Position(f.Pos()), "is there to share something that changes"})
			}
		}
	}
	return found
}
