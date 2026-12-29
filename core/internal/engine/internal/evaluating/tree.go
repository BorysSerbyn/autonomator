package evaluating

type Tree struct {
	Top string
	Has Led
}

func TreeOf(top Heard) Tree {
	met := map[string]Heard{top.Name(): top}
	return Tree{top.Name(), WhatLeadsTo(top.Name(), func(name string) (hears []string) {
		if is := met[name]; is != nil {
			for _, in := range is.Wired().Hears {
				met[in.Name()] = in.Output
				hears = append(hears, in.Name())
			}
		}
		return hears
	})}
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
