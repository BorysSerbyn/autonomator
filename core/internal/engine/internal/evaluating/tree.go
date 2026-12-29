package evaluating

type Tree struct {
	Top string
	Has map[string]bool
}

func TreeOf(top Heard) Tree {
	t := Tree{Top: top.Name(), Has: map[string]bool{}}
	t.takesIn(Trigger{Output: top})
	return t
}

func (t Tree) takesIn(is Trigger) {
	if t.Has[is.Name()] {
		return
	}
	t.Has[is.Name()] = true
	if is.Output != nil {
		for _, below := range is.Output.Wired().Hears {
			t.takesIn(below)
		}
	}
}
