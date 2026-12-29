package evaluating

type Tree struct {
	Top string
	Has Led
}

func TreeOf(top Heard) Tree {
	return Tree{top.Name(), WhatLeadsTo(top)}
}

type Led map[string]bool

func WhatLeadsTo(tops ...Heard) Led {
	led := Led{}
	for _, top := range tops {
		led.takesIn(Trigger{Output: top})
	}
	return led
}

func (l Led) takesIn(is Trigger) {
	if l[is.Name()] {
		return
	}
	l[is.Name()] = true
	if is.Output != nil {
		for _, below := range is.Output.Wired().Hears {
			l.takesIn(below)
		}
	}
}
