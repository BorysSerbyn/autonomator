package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "usage: writes <module dir> <package pattern> <judgements file> <beside the graph file>")
		os.Exit(2)
	}
	found, err := check(os.Args[1], os.Args[2], os.Args[3], os.Args[4])
	if err != nil {
		fmt.Fprintln(os.Stderr, "writes:", err)
		os.Exit(2)
	}
	for _, f := range found {
		fmt.Println(f)
	}
	if len(found) > 0 {
		fmt.Println("\n" + advice)
		os.Exit(1)
	}
	fmt.Println("writes: a thing changes only in its values, an action hands its change over, an evaluator's function reads only its inputs; and nothing is remembered beside the graph")
}

const advice = `What a thing holds and changes is a value (looper.Value), written with the write only the writer hands out: it says
itself that it changed, and refuses a hook that isn't its own thing's. Any other field of a thing is set while the thing
joins the graph, and never after: nobody would hear it change. An action changes nothing itself: an element's returns its
change, a reporter's what it tells, and an automation's run uses what its run context gives it. When something else
should change too, that thing is triggered by this one and changes itself. What exists follows from what each thing holds
(Implies): change what the thing holds.

An evaluator's function uses nothing but its inputs (coding-standards), so what sets it off is one list: make what it
reads an input, a piece of its own node's state, where a sensor or a controller put it, or an evaluator's output. What
it needs of a node below, it gets as an offer (Combined). What can't be so is named in the judgements file, with why.

What the app remembers is state, and belongs on a node (coding-standards): a variable of the whole program that changes
while it runs, or one worked out once and kept, is a second graph nobody sees, and so is what a lock in the engine
guards. Put it in a value on the thing it's about. What isn't state is named in the beside the graph file, with why.`

type loaded struct {
	all    []*packages.Package
	engine *packages.Package
}

var machinery = []string{"graph", "App", "Loop"}

var values = []string{"Value", "NamedValue", "kept"}

var systems = []string{"linux", "darwin", "windows"}

func check(dir, pattern, judgementsPath, besidePath string) ([]string, error) {
	excused, err := readExceptions(judgementsPath)
	if err != nil {
		return nil, err
	}
	allowed, err := readExceptions(besidePath)
	if err != nil {
		return nil, err
	}
	pkgs, err := load(dir, pattern)
	if err != nil {
		return nil, err
	}
	seen, excuses, there := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var found []string
	add := func(line string) {
		if !seen[line] {
			seen[line] = true
			found = append(found, line)
		}
	}
	for _, l := range pkgs {
		p := l.engine
		for _, name := range namesGone(p.Types) {
			add(fmt.Sprintf("%s: nothing is called that any more: say in tools/writes what took its place, or it checks nothing", name))
		}
		graph := programOf(l.all, p)
		for _, w := range slices.Concat(graph.evaluatesBeyondItsInputs(excused, excuses), bareAtomics(p)) {
			add(w)
		}
		for _, r := range besideTheGraph(l.all, p) {
			by := slices.IndexFunc(allowed, func(pattern string) bool { ok, _ := path.Match(pattern, r.name); return ok })
			if by < 0 {
				add(r.String())
				continue
			}
			there[allowed[by]] = true
		}
		for _, w := range callsAndWrites(p).afterItJoined() {
			add(w.String())
		}
		for _, w := range actionWrites(p) {
			add(w)
		}
	}
	for _, name := range excused {
		if !excuses[name] {
			add(fmt.Sprintf("%s: %s excuses no read now: take it out", judgementsPath, name))
		}
	}
	for _, name := range allowed {
		if !there[name] {
			add(fmt.Sprintf("%s: nothing called %s is remembered beside the graph now: take it out", besidePath, name))
		}
	}
	slices.Sort(found)
	return found, nil
}

var namesRead = slices.Concat(handedOver, machinery, askTheDaemon, []string{givenToARun, "Mutation", "thing", "question"})

func namesGone(p *types.Package) (gone []string) {
	for _, name := range namesRead {
		if lookedUp(p, name) == nil {
			gone = append(gone, name)
		}
	}
	state := importedBy(importedBy(p, looper), looperState)
	for _, name := range append(values, "Write") {
		if state == nil || state.Scope().Lookup(name) == nil {
			gone = append(gone, "state."+name)
		}
	}
	methodsRead := maps.Clone(changeMemory)
	methodsRead["graph"] = append(slices.Clone(methodsRead["graph"]), "join")
	for on, methods := range methodsRead {
		t := lookedUp(p, on)
		for _, name := range methods {
			if t != nil {
				if m, _, _ := types.LookupFieldOrMethod(types.NewPointer(t.Type()), true, p, name); m == nil {
					gone = append(gone, on+"."+name)
				}
			}
		}
	}
	if t := p.Scope().Lookup(automationsNode); t == nil {
		gone = append(gone, automationsNode)
	} else if m, _, _ := types.LookupFieldOrMethod(types.NewPointer(t.Type()), true, p, makesItsHook); m == nil {
		gone = append(gone, automationsNode+"."+makesItsHook)
	}
	return gone
}

const looper, looperState = "/internal/looper", looper + "/internal/state"

func lookedUp(engine *types.Package, name string) types.Object {
	is := engine.Scope().Lookup(name)
	if in := importedBy(engine, looper); is == nil && in != nil {
		return in.Scope().Lookup(name)
	}
	return is
}

func importedBy(p *types.Package, path string) *types.Package {
	if p == nil {
		return nil
	}
	for _, in := range p.Imports() {
		if strings.HasSuffix(in.Path(), path) {
			return in
		}
	}
	return nil
}

func readExceptions(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for n, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		name, why, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(why) == "" {
			return nil, fmt.Errorf("%s:%d: write an exception as `function or file: why`", path, n+1)
		}
		names = append(names, strings.TrimSpace(name))
	}
	return names, nil
}

type write struct {
	at    token.Position
	in    string
	field string
}

func (w write) String() string {
	return fmt.Sprintf("%s:%d: %s changes %s, which isn't a value: nobody hears that it changed", w.at.Filename, w.at.Line, w.in, w.field)
}

type function struct {
	name    string
	file    string
	recv    types.Type
	callers []*function
	escapes bool
	writes  []write
}

type calls struct {
	p      *packages.Package
	owner  map[*types.Var]string
	funcs  map[*types.Func]*function
	making map[types.Object]bool
	later  []*function
}

func callsAndWrites(p *packages.Package) *calls {
	c := &calls{p: p, owner: nodeFields(p.Types), funcs: map[*types.Func]*function{}, making: map[types.Object]bool{}}
	var decls []*ast.FuncDecl
	for _, f := range p.Syntax {
		if strings.HasSuffix(p.Fset.Position(f.Pos()).Filename, "_test.go") {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				decls = append(decls, fn)
				f := p.TypesInfo.Defs[fn.Name].(*types.Func)
				c.funcs[f] = &function{name: funcName(fn), file: filepath.Base(p.Fset.Position(fn.Pos()).Filename), recv: recvType(f)}
			}
		}
	}
	for _, fn := range decls {
		c.inspect(c.funcs[p.TypesInfo.Defs[fn.Name].(*types.Func)], fn.Body)
	}
	return c
}

const joins = "graph.join"

func asItJoins(f *function) bool {
	return f.name == joins || f.recv != nil && strings.HasSuffix(f.name, ".Tend")
}

func (c *calls) afterItJoined() []write {
	joining := map[*function]bool{}
	for _, f := range c.funcs {
		joining[f] = asItJoins(f) || len(f.callers) > 0 && !f.escapes
	}
	for changed := true; changed; {
		changed = false
		for _, f := range c.funcs {
			if joining[f] && !asItJoins(f) && slices.ContainsFunc(f.callers, func(by *function) bool { return !joining[by] }) {
				joining[f], changed = false, true
			}
		}
	}
	var out []write
	for _, f := range slices.AppendSeq(slices.Clone(c.later), maps.Values(c.funcs)) {
		if !joining[f] {
			out = append(out, f.writes...)
		}
	}
	return out
}

func runsLater(t types.Type) bool {
	sig, ok := t.(*types.Signature)
	return ok && sig.Params().Len() > 0 && slices.Contains([]string{"Context", "Write"}, namedOf(sig.Params().At(0).Type()))
}

func recvType(f *types.Func) types.Type {
	if r := f.Type().(*types.Signature).Recv(); r != nil {
		return r.Type()
	}
	return nil
}

func (c *calls) dispatched(f *types.Func) []*function {
	if callee := c.funcs[f.Origin()]; callee != nil {
		return []*function{callee}
	}
	i, ok := types.Unalias(recvTypeOr(f)).Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var to []*function
	for g, callee := range c.funcs {
		if g.Name() == f.Name() && callee.recv != nil && (types.Implements(callee.recv, i) || types.Implements(types.NewPointer(callee.recv), i)) {
			to = append(to, callee)
		}
	}
	return to
}

func recvTypeOr(f *types.Func) types.Type {
	if t := recvType(f); t != nil {
		return t
	}
	return types.Typ[types.Invalid]
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	t := fn.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	switch x := t.(type) {
	case *ast.IndexExpr:
		t = x.X
	case *ast.IndexListExpr:
		t = x.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

func (c *calls) inspect(in *function, body ast.Node) {
	called := map[*ast.Ident]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				id, ok := lhs.(*ast.Ident)
				switch {
				case !ok:
					c.fieldWrite(in, lhs)
				case len(n.Lhs) == len(n.Rhs) && made(n.Rhs[i]):
					c.making[c.p.TypesInfo.ObjectOf(id)] = true
				}
			}
		case *ast.FuncLit:
			if runsLater(c.p.TypesInfo.TypeOf(n)) {
				runs := &function{name: in.name + ", once it runs", recv: in.recv}
				c.later = append(c.later, runs)
				c.inspect(runs, n.Body)
				return false
			}
		case *ast.CallExpr:
			if id := calledIdent(n.Fun); id != nil {
				called[id] = !c.onMade(n.Fun)
			}
		case *ast.Ident:
			if f, ok := c.p.TypesInfo.Uses[n].(*types.Func); ok {
				for _, callee := range c.dispatched(f) {
					onCall, isCall := called[n]
					switch {
					case onCall:
						callee.callers = append(callee.callers, in)
					case !isCall:
						callee.escapes = true
					}
				}
			}
		case *ast.IncDecStmt:
			c.fieldWrite(in, n.X)
		}
		return true
	})
}

func (c *calls) onMade(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	base, ok := sel.X.(*ast.Ident)
	return ok && c.making[c.p.TypesInfo.Uses[base]]
}

func made(e ast.Expr) bool {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = u.X
	}
	switch x := e.(type) {
	case *ast.CompositeLit:
		return true
	case *ast.CallExpr:
		id := calledIdent(x.Fun)
		return id != nil && strings.HasPrefix(id.Name, "new")
	}
	return false
}

func calledIdent(fun ast.Expr) *ast.Ident {
	for {
		switch x := fun.(type) {
		case *ast.ParenExpr:
			fun = x.X
		case *ast.IndexExpr:
			fun = x.X
		case *ast.IndexListExpr:
			fun = x.X
		case *ast.SelectorExpr:
			return x.Sel
		case *ast.Ident:
			return x
		default:
			return nil
		}
	}
}

func fromAtomic(t types.Type) bool {
	named, ok := t.(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "sync/atomic"
}

func isValue(t types.Type) bool { return slices.Contains(values, namedOf(t)) }

func bareAtomics(p *packages.Package) (found []string) {
	for f, owner := range nodeFields(p.Types) {
		if fromAtomic(f.Type()) {
			found = append(found, fmt.Sprintf("%s: %s.%s is a bare atomic, whose changes nobody hears: make it a value", p.Fset.Position(f.Pos()), owner, f.Name()))
		}
	}
	return found
}

func (c *calls) fieldWrite(in *function, e ast.Expr) {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
			continue
		case *ast.StarExpr:
			e = x.X
			continue
		case *ast.IndexExpr:
			e = x.X
			continue
		case *ast.Ident:
			return
		case *ast.SelectorExpr:
			if base, ok := x.X.(*ast.Ident); ok && c.making[c.p.TypesInfo.Uses[base]] {
				return
			}
			if s, ok := c.p.TypesInfo.Selections[x]; ok && s.Kind() == types.FieldVal {
				if owner, ok := c.owner[s.Obj().(*types.Var)]; ok {
					in.writes = append(in.writes, write{at: c.p.Fset.Position(x.Sel.Pos()), in: in.name, field: owner + "." + x.Sel.Name})
					return
				}
			}
			e = x.X
			continue
		}
		return
	}
}

func nodeFields(pkg *types.Package) map[*types.Var]string {
	node := nodeInterface(pkg)
	if node == nil {
		return nil
	}
	held := map[*types.TypeName]bool{}
	var hold func(t types.Type)
	hold = func(t types.Type) {
		for {
			switch x := types.Unalias(t).(type) {
			case *types.Pointer:
				if holdsNodes(x.Elem(), node) {
					return
				}
				t = x.Elem()
				continue
			case *types.Slice:
				t = x.Elem()
				continue
			case *types.Map:
				t = x.Elem()
				continue
			}
			break
		}
		named, ok := types.Unalias(t).(*types.Named)
		if !ok || named.Obj().Pkg() != pkg || held[named.Obj()] || slices.Contains(machinery, named.Obj().Name()) || isValue(named) {
			return
		}
		st, ok := named.Underlying().(*types.Struct)
		if !ok {
			return
		}
		held[named.Obj()] = true
		for f := range st.Fields() {
			hold(f.Type())
		}
	}
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		if t := tn.Type(); types.Implements(t, node) || types.Implements(types.NewPointer(t), node) {
			hold(t)
		}
	}
	owner := map[*types.Var]string{}
	for tn := range held {
		st := tn.Type().Underlying().(*types.Struct)
		for f := range st.Fields() {
			owner[f] = tn.Name()
		}
	}
	return owner
}

func holdsNodes(t types.Type, node *types.Interface) bool {
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for f := range st.Fields() {
		ft := f.Type()
		for {
			switch x := ft.(type) {
			case *types.Map:
				ft = x.Elem()
				continue
			case *types.Slice:
				ft = x.Elem()
				continue
			}
			break
		}
		if i, ok := ft.Underlying().(*types.Interface); ok && types.Identical(i, node) {
			return true
		}
	}
	return false
}

func nodeInterface(pkg *types.Package) *types.Interface {
	for _, imp := range pkg.Imports() {
		if strings.HasSuffix(imp.Path(), "/statustree") {
			if n := imp.Scope().Lookup("Node"); n != nil {
				i, _ := n.Type().Underlying().(*types.Interface)
				return i
			}
		}
	}
	return nil
}

const theCore = "./..."

func load(dir, pattern string) ([]loaded, error) {
	pkgs := make([]loaded, len(systems))
	errs := make([]error, len(systems))
	var wg sync.WaitGroup
	for i, goos := range systems {
		wg.Go(func() {
			cfg := &packages.Config{Dir: dir, Env: append(os.Environ(), "GOOS="+goos),
				Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports}
			all, err := packages.Load(cfg, theCore)
			if err != nil {
				errs[i] = err
				return
			}
			for _, p := range all {
				if len(p.Errors) > 0 {
					errs[i] = fmt.Errorf("%s: %w", goos, p.Errors[0])
				}
				if strings.HasSuffix(p.PkgPath, strings.TrimPrefix(pattern, ".")) {
					pkgs[i] = loaded{all, p}
				}
			}
			if pkgs[i].engine == nil {
				errs[i] = fmt.Errorf("%s: no such package", pattern)
			}
		})
	}
	wg.Wait()
	return pkgs, errors.Join(errs...)
}
