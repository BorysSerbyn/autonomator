package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type appStream struct {
	leafOfTheApp
	tending
	name  string
	told  subscribedTo
	lines func(judgements) streams.Lines
}

func (n *appStream) Name() string { return n.name }

func (n *appStream) Key() string { return streamKey + n.Name() }

func (*appStream) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func announcements() []statustree.Node {
	return []statustree.Node{
		&appStream{name: appevents.Stream.Name, lines: func(j judgements) streams.Lines { return j.appEventLines }},
		&appStream{name: string(theStatus)},
		&appStream{name: whatsAskedFor},
	}
}
