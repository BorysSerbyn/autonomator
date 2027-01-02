package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type appStream struct {
	leafOfTheApp
	tending
	name string
	from func(*graph) source[streams.Read]
}

func (n *appStream) Name() string { return n.name }

func (n *appStream) Key() string { return streamKey + n.Name() }
