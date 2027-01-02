package evaluating

type Tree struct {
	Top string
	Has Led
}

func TreeOf(top string, hears func(name string) []string) Tree {
	return Tree{top, WhatLeadsTo(top, hears)}
}

type Led map[string]bool

func WhatLeadsTo(top string, hears func(name string) []string) Led {
	led := Led{}
	var takesIn func(name string)
	takesIn = func(name string) {
		if led[name] {
			return
		}
		led[name] = true
		for _, below := range hears(name) {
			takesIn(below)
		}
	}
	takesIn(top)
	return led
}
