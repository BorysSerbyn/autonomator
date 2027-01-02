package main

import (
	"fmt"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

const evaluating = "/evaluating"

var takesAFunction = regexp.MustCompile(`^(Of[0-9]+|Each)$`)

var beside = []string{"os", "os/exec", "net", "net/http", "syscall", "sync", "sync/atomic", "math/rand", "time.Now", "time.Since", "time.Until"}

type judged struct {
	c       *engineCode
	excused []string
	excuses map[string]bool
	seen    map[*ssa.Function]bool
	found   []string
}

func (c *engineCode) evaluatesBeyondItsInputs(excused []string, excuses map[string]bool) []string {
	j := &judged{c: c, excused: excused, excuses: excuses, seen: map[*ssa.Function]bool{}}
	given := 0
	for _, f := range c.functions {
		if f.Pkg != c.p && (f.Origin() == nil || f.Origin().Pkg != c.p) || strings.HasSuffix(f.Prog.Fset.Position(f.Pos()).Filename, "_test.go") {
			continue
		}
		for _, b := range f.Blocks {
			for _, in := range b.Instrs {
				if call, ok := in.(ssa.CallInstruction); ok && givesAFunction(call.Common()) {
					given++
					j.given(call.Common().Args[len(call.Common().Args)-1])
				}
			}
		}
	}
	if given == 0 {
		return []string{"nothing is given to a function of " + evaluating + " any more: say in tools/writes what took its place, or it checks nothing"}
	}
	return j.found
}

func isIn(f *types.Func, pkg string) bool {
	return f != nil && f.Pkg() != nil && strings.HasSuffix(f.Pkg().Path(), pkg)
}

func partsOfInputs(f *ssa.Function) map[ssa.Instruction]bool {
	parts := map[ssa.Instruction]bool{}
	for _, b := range f.Blocks {
		for _, in := range b.Instrs {
			if call, ok := in.(ssa.CallInstruction); ok && makesAnInput(call.Common()) {
				parts[in] = true
				for _, arg := range call.Common().Args {
					if made, ok := arg.(ssa.Instruction); ok {
						parts[made] = true
					}
				}
			}
		}
	}
	return parts
}

func calledFunc(call *ssa.CallCommon) *types.Func {
	if f := call.StaticCallee(); f != nil {
		of, _ := f.Object().(*types.Func)
		return of
	}
	return nil
}

func makesAnInput(call *ssa.CallCommon) bool { return isIn(calledFunc(call), evaluating) }

func givesAFunction(call *ssa.CallCommon) bool {
	return makesAnInput(call) && takesAFunction.MatchString(calledFunc(call).Name())
}

func (j *judged) given(v ssa.Value) {
	if to, ok := v.(*ssa.ChangeType); ok {
		v = to.X
	}
	if f := functionOf(v); f != nil {
		j.follow(f, nil)
		return
	}
	j.found = append(j.found, fmt.Sprintf("%s: an evaluator's function that can't be followed: name it where it's given", v.Parent().Prog.Fset.Position(v.Pos())))
}

func (j *judged) follow(f *ssa.Function, by []string) {
	if j.seen[f] {
		return
	}
	j.seen[f] = true
	name := writerName(f)
	if slices.Contains(j.excused, name) {
		j.excuses[name] = true
		return
	}
	by = append(slices.Clone(by), name)
	ofAnInput := partsOfInputs(f)
	for _, b := range f.Blocks {
		for _, in := range b.Instrs {
			if ofAnInput[in] {
				continue
			}
			switch x := in.(type) {
			case *ssa.FieldAddr:
				if m := j.machine(x.X.Type()); m != "" {
					j.reads(f, x.Pos(), by, "the "+m)
				}
			case ssa.CallInstruction:
				for _, to := range j.c.callees(x.Common()) {
					j.called(f, to, x.Pos(), by)
				}
			}
			for _, v := range in.Operands(nil) {
				if made, ok := (*v).(*ssa.MakeClosure); ok {
					j.follow(made.Fn.(*ssa.Function), by)
				} else if handed, ok := (*v).(*ssa.Function); ok {
					j.called(f, handed, in.Pos(), by)
				}
			}
		}
	}
}

func (j *judged) called(f, to *ssa.Function, at token.Pos, by []string) {
	switch {
	case to.Signature.Recv() != nil && (j.machine(to.Signature.Recv().Type()) != "" || isValue(pointee(to.Signature.Recv().Type()))):
		j.reads(f, at, by, writerName(to))
	case to.Object() != nil && to.Object().Pkg() != nil && isBeside(to.Object().Pkg().Path(), to.Name()):
		j.reads(f, at, by, to.Object().Pkg().Path()+"."+to.Name())
	default:
		j.follow(to, by)
	}
}

func (j *judged) machine(t types.Type) string {
	if n, ok := pointee(t).(*types.Named); ok && (n.Obj().Pkg() == j.c.p.Pkg || n.Obj().Pkg() != nil && strings.HasSuffix(n.Obj().Pkg().Path(), looper)) && slices.Contains(machinery, n.Obj().Name()) {
		return n.Obj().Name()
	}
	return ""
}

func (j *judged) reads(f *ssa.Function, at token.Pos, by []string, what string) {
	j.found = append(j.found, fmt.Sprintf("%s: an evaluator's function reads %s, which isn't one of its inputs: %s", f.Prog.Fset.Position(at), what, strings.Join(by, " > ")))
}

func isBeside(pkg, name string) bool {
	return slices.Contains(beside, pkg) && !strings.HasPrefix(name, "Once") || slices.Contains(beside, pkg+"."+name)
}
