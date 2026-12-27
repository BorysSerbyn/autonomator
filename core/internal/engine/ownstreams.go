package engine

import (
	"context"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func (g *graph) stream(of thing, name string, from source, on ...fromStateChange) {
	b, logs := builtIn(name)
	if !logs {
		b = builtInStream{streams.Stream{Name: name, Mode: streams.ModeLive, LineCap: serve.MaxMessage}, name}
		if name == theClock {
			b.doing = "tell the time"
		}
	}
	s := &heldStream{stateAndLog: stateAndLog{inMemory: !logs}, Stream: b.Stream, doing: b.doing, from: from}
	its, called := "its subscribers", "it"
	if len(of.tendedBy().streams) > 0 {
		its, called = "the subscribers of "+name, name
	}
	of.tendedBy().streams = append(of.tendedBy().streams, s)
	g.keepsSubscribers(of, name, does("keep the subscribers of "+name+" of "+calledByKey(of.Key())).shortly("keep "+its), func(of thing) *subscribedTo { return &heldBy(of, name).subscribedTo })
	start := g.startsAndStops(of, name, s.needed)
	differs := func(string) bool { return start(g.app).do != nil }
	g.starts(of, g.actuator(of, does("start and stop "+name+" of "+calledByKey(of.Key())).shortly("start and stop "+called), said.Text{}, pace{}, start, changeTo(of).bringing(differs), append(on, changeTo(&configFile{}).bringing(differs))...))
	if logs {
		g.prunes(of, does("prune the log of "+name).shortly("prune its log"), pruneLog(of, func(of thing) *stateAndLog { return heldBy(of, name) }))
	}
}

func (g *graph) starts(of thing, starter *Actuator) {
	of.tendedBy().starters = append(of.tendedBy().starters, starter)
}

func heldBy(of thing, stream string) *stateAndLog {
	for _, s := range of.tendedBy().streams {
		if s.Name == stream {
			return &s.stateAndLog
		}
	}
	return &stateAndLog{}
}

func always(lines streams.Lines) source {
	return func() (streams.Lines, string, bool) { return lines, "", true }
}

func (g *graph) onceJudged(lines func(judgements) streams.Lines) source {
	return func() (streams.Lines, string, bool) {
		if g.judged == nil {
			return nil, "", false
		}
		return lines(g.judged), "", true
	}
}

func watching(paths func() []string) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error { return watch.Print(ctx, w, paths, watch.Every) }
}

const watchingMyFiles = "watch the installations"

func watchMyFiles(l Layout) streams.Lines {
	return watching(func() []string {
		paths := []string{l.Config()}
		for _, s := range fileStores {
			paths = append(paths, s.watched(l)...)
		}
		return paths
	})
}

type appStream struct {
	leafOfTheApp
	tending
	name  string
	told  subscribedTo
	lines func(judgements) streams.Lines
}

func (n *appStream) Name() string              { return n.name }
func (n *appStream) Key() string               { return streamKey + n.Name() }
func (*appStream) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func announcements() []statustree.Node {
	return []statustree.Node{
		&appStream{name: appevents.Stream.Name, lines: func(j judgements) streams.Lines { return j.appEventLines }},
		&appStream{name: string(theStatus)},
		&appStream{name: whatsAskedFor},
	}
}

func (g *graph) readingHooks() []Hook {
	var out []Hook
	for _, n := range all[thing](g) {
		for _, s := range n.tendedBy().sensors {
			if s.inForce() {
				out = append(out, s)
			}
		}
	}
	return out
}
