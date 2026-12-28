package engine

type appStream struct {
	leafOfTheApp
	tending
	name  string
	told  subscribedTo
	lines func(*graph) source
}

func (n *appStream) Name() string { return n.name }

func (n *appStream) Key() string { return streamKey + n.Name() }
