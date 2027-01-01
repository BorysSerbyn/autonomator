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
	if len(os.Args) != 6 {
		fmt.Fprintln(os.Stderr, "usage: writes <module dir> <package pattern> <interim writers file> <judgements file> <beside the graph file>")
		os.Exit(2)
	}
	found, err := check(os.Args[1], os.Args[2], os.Args[3], os.Args[4], os.Args[5])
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
	fmt.Println("writes: nothing but the writer writes a node, an action hands its change over, an element's is only of its own thing, but the app's, and only the app makes what exists and subscribes the evaluators; and an evaluator's function reads only its inputs; and nothing is remembered beside the graph")
}

const advice = `Only the writer writes (coding-standards): write a change as a Mutation's apply, or as a changing
func, and hand it over. A writer that can't move yet is named in the interim writers file, with the phase
that moves it; take its line out when it does. An action changes nothing itself: an element's returns its
change, a reporter's what it tells, and an automation's run uses what its run context gives it. An element's
change writes only the thing it's handed: when something else should change too, that thing is triggered by
this one and changes itself. Only the app's may change any thing. What a thing holds is a value (value.go), which says itself that it changed: a
bare atomic changes and nobody hears it. What exists follows from what each thing holds (Implies), and the
app's element makes it: change what the thing holds.

Every hook is a flow, and one of those in the table that heads hook.go: a new type is one more line there, never
a type with a Fire, nor a flow the table doesn't have. Only the stream an evaluator's output goes through isn't one.
Only the sequencer fires a hook: what should run it is an event it hears (whatjusthappened.go has those the app says itself).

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

var machinery = []string{"graph", "App", "writer"}

var values = []string{"value", "ownValue", "namedValue", heldInAValue}

const heldInAValue = "kept"

var systems = []string{"linux", "darwin", "windows"}

func check(dir, pattern, writersPath, judgementsPath, besidePath string) ([]string, error) {
	interim, err := readExceptions(writersPath)
	if err != nil {
		return nil, err
	}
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
		graph := programOf(l.all, p, interim)
		for _, w := range slices.Concat(graph.writesBeyondItsThing(), graph.evaluatesBeyondItsInputs(excused, excuses), doesWhatOnlyTheAppDoes(p), runsBesideTheFlow(p), flowsNotInTheTable(p), bareAtomics(p)) {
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
		c := callsAndWrites(p)
		for _, w := range c.outsideTheWriter(interim) {
			add(w.String())
		}
		for _, w := range actionWrites(p) {
			add(w)
		}
		for _, name := range interim {
			if len(c.outsideTheWriter(slices.DeleteFunc(slices.Clone(interim), func(n string) bool { return n == name }))) == len(c.outsideTheWriter(interim)) {
				add(fmt.Sprintf("%s: %s excuses no write now: take it out", writersPath, name))
			}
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

var namesRead = slices.Concat(handedOver, machinery, values, askTheDaemon, []string{givenToARun, "Mutation", "thing", "question", appsNode, appsElement, "flow", evaluatorsStream})

func namesGone(p *types.Package) (gone []string) {
	for _, name := range namesRead {
		if p.Scope().Lookup(name) == nil {
			gone = append(gone, name)
		}
	}
	for on, methods := range changeMemory {
		t := p.Scope().Lookup(on)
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

const appsNode, appsElement, appsSubscriber = "appNode", "makeWhatShouldExist", "subscribes"

var onlyTheAppCalls = []struct{ pkg, method, in, what string }{
	{"/existing", "Becomes", appsElement, "makes what exists"},
	{"/sequencer", "Subscribe", appsSubscriber, "says who hears what"},
}

func doesWhatOnlyTheAppDoes(p *packages.Package) (found []string) {
	for _, f := range p.Syntax {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				m, _ := p.TypesInfo.Uses[id].(*types.Func)
				for _, only := range onlyTheAppCalls {
					if id.Name == only.method && fn.Name.Name != only.in && isIn(m, only.pkg) {
						found = append(found, fmt.Sprintf("%s: %s %s: only the app does that, in %s", p.Fset.Position(id.Pos()), funcName(fn), only.what, only.in))
					}
				}
				return true
			})
		}
	}
	return found
}

const evaluatorsStream = "outputStream"

func runsBesideTheFlow(p *packages.Package) (found []string) {
	hook := lookedUpIn(p, "/sequencer", "Hook")
	if hook == nil {
		return []string{"sequencer.Hook: nothing is called that any more: say in tools/writes what took its place, or it checks nothing"}
	}
	for id, is := range p.TypesInfo.Uses {
		if m, ok := is.(*types.Func); ok && m.Name() == "Fire" && m.Signature().Recv() != nil && types.Implements(m.Signature().Recv().Type(), hook) {
			found = append(found, fmt.Sprintf("%s: this runs a hook by itself: only the sequencer does that, so say what happened, as an event the hook hears", p.Fset.Position(id.Pos())))
		}
	}
	for _, is := range p.TypesInfo.Defs {
		t, ok := is.(*types.TypeName)
		if !ok || t.IsAlias() || t.Name() == "flow" || t.Name() == evaluatorsStream || types.IsInterface(t.Type()) {
			continue
		}
		if types.Implements(types.NewPointer(t.Type()), hook) {
			found = append(found, fmt.Sprintf("%s: %s is a hook of its own: every hook is a flow, which says what triggers it and what it puts out, but for the stream an evaluator's output goes through", p.Fset.Position(t.Pos()), t.Name()))
		}
	}
	return found
}

func lookedUpIn(p *packages.Package, pkg, name string) *types.Interface {
	for path, in := range p.Imports {
		if strings.HasSuffix(path, pkg) {
			if t := in.Types.Scope().Lookup(name); t != nil {
				is, _ := t.Type().Underlying().(*types.Interface)
				return is
			}
		}
	}
	return nil
}

func flowOf(t types.Type) *types.Named {
	if at, ok := types.Unalias(t).(*types.Pointer); ok {
		t = at.Elem()
	}
	f, ok := types.Unalias(t).(*types.Named)
	if !ok || f.Obj().Name() != "flow" || f.TypeArgs().Len() == 0 {
		return nil
	}
	for arg := range f.TypeArgs().Types() {
		if _, open := arg.(*types.TypeParam); open {
			return nil
		}
	}
	return f
}

func flowsNotInTheTable(p *packages.Package) (found []string) {
	flow := p.Types.Scope().Lookup("flow")
	if flow == nil {
		return nil
	}
	table := p.Fset.File(flow.Pos())
	var lines []types.Type
	for _, name := range p.Types.Scope().Names() {
		if t, ok := p.Types.Scope().Lookup(name).(*types.TypeName); ok && t.IsAlias() && p.Fset.File(t.Pos()) == table && flowOf(t.Type()) != nil {
			lines = append(lines, flowOf(t.Type()))
		}
	}
	for at, is := range p.TypesInfo.Types {
		if f := flowOf(is.Type); f != nil && !slices.ContainsFunc(lines, func(line types.Type) bool { return types.Identical(line, f) }) {
			found = append(found, fmt.Sprintf("%s: %s isn't in the table of flows, in %s", p.Fset.Position(at.Pos()), types.TypeString(f, types.RelativeTo(p.Types)), filepath.Base(table.Name())))
		}
	}
	return found
}

type write struct {
	at    token.Position
	in    string
	field string
}

func (w write) String() string {
	return fmt.Sprintf("%s:%d: %s writes %s outside the writer", w.at.Filename, w.at.Line, w.in, w.field)
}

type function struct {
	name    string
	file    string
	recv    types.Type
	applies bool
	callers []*function
	escapes bool
	writes  []write
}

type calls struct {
	p      *packages.Package
	owner  map[*types.Var]string
	change *types.Interface
	thing  *types.Interface
	funcs  map[*types.Func]*function
	making map[types.Object]bool
	later  []*function
}

func callsAndWrites(p *packages.Package) *calls {
	c := &calls{p: p, owner: nodeFields(p.Types), funcs: map[*types.Func]*function{}, making: map[types.Object]bool{}}
	if m := p.Types.Scope().Lookup("Mutation"); m != nil {
		c.change, _ = m.Type().Underlying().(*types.Interface)
	}
	if t := p.Types.Scope().Lookup("thing"); t != nil {
		c.thing, _ = t.Type().Underlying().(*types.Interface)
	}
	var decls []*ast.FuncDecl
	for _, f := range p.Syntax {
		if strings.HasSuffix(p.Fset.Position(f.Pos()).Filename, "_test.go") {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				decls = append(decls, fn)
				f := p.TypesInfo.Defs[fn.Name].(*types.Func)
				c.funcs[f] = &function{name: funcName(fn), file: filepath.Base(p.Fset.Position(fn.Pos()).Filename), recv: recvType(f), applies: c.applies(fn)}
			}
		}
	}
	for _, fn := range decls {
		c.inspect(c.funcs[p.TypesInfo.Defs[fn.Name].(*types.Func)], fn.Body)
	}
	return c
}

func (c *calls) outsideTheWriter(interim []string) []write {
	byTheWriter := map[*function]bool{}
	for _, f := range c.funcs {
		byTheWriter[f] = f.applies || excused(f, interim) || len(f.callers) > 0 && !f.escapes
	}
	for changed := true; changed; {
		changed = false
		for _, f := range c.funcs {
			if byTheWriter[f] && !f.applies && !excused(f, interim) && slices.ContainsFunc(f.callers, func(by *function) bool { return !by.applies && !byTheWriter[by] }) {
				byTheWriter[f], changed = false, true
			}
		}
	}
	var out []write
	for _, f := range slices.AppendSeq(slices.Clone(c.later), maps.Values(c.funcs)) {
		if !byTheWriter[f] {
			out = append(out, f.writes...)
		}
	}
	return out
}

func givenAContext(t types.Type) bool {
	sig, ok := t.(*types.Signature)
	return ok && sig.Params().Len() > 0 && namedOf(sig.Params().At(0).Type()) == "Context"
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

func excused(f *function, interim []string) bool {
	return slices.ContainsFunc(interim, func(pattern string) bool {
		name, _ := path.Match(pattern, f.name)
		file, _ := path.Match(pattern, f.file)
		return name || file
	})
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

func (c *calls) isChange(t types.Type) bool {
	return c.change != nil && t != nil && (types.Implements(t, c.change) || types.Implements(types.NewPointer(t), c.change))
}

func (c *calls) isOwnChange(t types.Type) bool {
	sig, ok := t.(*types.Signature)
	if !ok || c.thing == nil || sig.Params().Len() != 1 || sig.Results().Len() != 1 {
		return false
	}
	return types.Implements(sig.Params().At(0).Type(), c.thing) && types.Identical(sig.Results().At(0).Type(), types.Universe.Lookup("error").Type())
}

func (c *calls) applies(fn *ast.FuncDecl) bool {
	if fn.Recv == nil || fn.Name.Name != "apply" || len(fn.Recv.List) == 0 {
		return false
	}
	return c.isChange(c.p.TypesInfo.TypeOf(fn.Recv.List[0].Type))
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
			if !in.applies && c.isOwnChange(c.p.TypesInfo.TypeOf(n)) {
				c.inspect(&function{name: in.name, applies: true}, n.Body)
				return false
			}
			if !in.applies && givenAContext(c.p.TypesInfo.TypeOf(n)) {
				runs := &function{name: in.name + ", once it runs", recv: in.recv}
				c.later = append(c.later, runs)
				c.inspect(runs, n.Body)
				return false
			}
		case *ast.CallExpr:
			for _, arg := range n.Args {
				if of, ok := c.p.TypesInfo.Uses[calledIdent(n.Fun)].(*types.Func); ok && isIn(of, evaluating) {
					break
				}
				if field, ok := arg.(*ast.UnaryExpr); ok && field.Op == token.AND && isValue(c.p.TypesInfo.TypeOf(field.X)) {
					c.fieldWrite(in, field.X)
				}
			}
			if tv, ok := c.p.TypesInfo.Types[n.Fun]; ok && tv.IsType() && c.isChange(tv.Type) {
				for _, arg := range n.Args {
					c.inspect(&function{name: in.name, applies: true}, arg)
				}
				return false
			}
			if id := calledIdent(n.Fun); id != nil {
				called[id] = !c.onMade(n.Fun)
			}
			c.writesValue(in, n)
		case *ast.Ident:
			if f, ok := c.p.TypesInfo.Uses[n].(*types.Func); ok {
				for _, callee := range c.dispatched(f) {
					onCall, isCall := called[n]
					switch {
					case onCall:
						callee.callers = append(callee.callers, in)
					case isCall, c.isOwnChange(c.p.TypesInfo.TypeOf(n)):
					case !in.applies:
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

var (
	atomicWrites = []string{"Store", "Swap", "CompareAndSwap", "Add", "And", "Or"}
	valueWrites  = []string{"Store", "Swap", "holds"}
)

func (c *calls) writesValue(in *function, call *ast.CallExpr) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !slices.Contains(valueWrites, sel.Sel.Name) {
		return
	}
	if fn, ok := c.p.TypesInfo.Uses[sel.Sel].(*types.Func); ok && isValue(pointee(recvTypeOr(fn))) {
		c.fieldWrite(in, sel.X)
	}
}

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
			switch x := t.(type) {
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
		named, ok := t.(*types.Named)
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
