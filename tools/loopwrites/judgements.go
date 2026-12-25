package main

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

var judging = []string{"Verdict", "Activity", "Offers", "Combined"}

var outside = []string{"os", "os/exec", "net", "net/http", "syscall"}

type judged struct {
	c       *engineCode
	excused []string
	excuses map[string]bool
	seen    map[*ssa.Function]bool
	found   []string
}

func (c *engineCode) judgesBeyondItsNode(excused []string, excuses map[string]bool) []string {
	j := &judged{c: c, excused: excused, excuses: excuses}
	for _, f := range c.functions {
		if f.Pkg == c.p && f.Synthetic == "" && f.Signature.Recv() != nil && slices.Contains(judging, f.Name()) && types.Implements(f.Signature.Recv().Type(), c.node) {
			j.seen = map[*ssa.Function]bool{}
			j.follow(f, nil)
		}
	}
	return j.found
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
	for _, b := range f.Blocks {
		for _, in := range b.Instrs {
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
	case to.Signature.Recv() != nil && j.machine(to.Signature.Recv().Type()) != "":
		j.reads(f, at, by, writerName(to))
	case to.Object() != nil && to.Object().Pkg() != nil && slices.Contains(outside, to.Object().Pkg().Path()):
		j.reads(f, at, by, to.Object().Pkg().Path()+"."+to.Name())
	default:
		j.follow(to, by)
	}
}

func (j *judged) machine(t types.Type) string {
	if n, ok := pointee(t).(*types.Named); ok && n.Obj().Pkg() == j.c.p.Pkg && slices.Contains(machinery, n.Obj().Name()) {
		return n.Obj().Name()
	}
	return ""
}

func (j *judged) reads(f *ssa.Function, at token.Pos, by []string, what string) {
	j.found = append(j.found, fmt.Sprintf("%s: a judgement reads %s, which isn't its node's: %s", f.Prog.Fset.Position(at), what, strings.Join(by, " > ")))
}
