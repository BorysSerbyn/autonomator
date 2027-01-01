package state

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type News struct {
	Stream string
	Events []occurrence.Observed
}

type State struct {
	Signals func(by context.Context, streams []string)
	HandsOn func(news News)

	mu        sync.Mutex
	waiting   atomic.Int32
	noneWaits sync.Cond
	changed   chan struct{}
	news      []News
	streams
}

func New() *State {
	s := &State{changed: make(chan struct{}), streams: streams{has: map[string]bool{}, movedIn: map[string]int{}, heardBy: map[string][]*listener{}, each: map[any][]*listener{}}}
	s.noneWaits.L = &s.mu
	return s
}

func (s *State) Write(by context.Context, write func() error) error {
	news, err := s.writes(by, write)
	for _, each := range news {
		s.HandsOn(each)
	}
	return err
}

func (s *State) HasNews(stream string, evs []occurrence.Observed) {
	s.news = append(s.news, News{stream, evs})
}

func (s *State) writes(by context.Context, write func() error) (news []News, err error) {
	s.waiting.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting.Add(-1) == 0 {
		s.noneWaits.Broadcast()
	}
	err = write()
	s.signals(by, s.passedOn())
	news, s.news = s.news, nil
	return news, err
}

func (s *State) Between(do func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.waiting.Load() > 0 {
		s.noneWaits.Wait()
	}
	do()
}

func (s *State) PassesOn(by context.Context, pipe string) {
	if len(s.heardBy[pipe]) == 0 {
		return
	}
	s.Moved(pipe)
	s.signals(by, slices.DeleteFunc(s.passedOn(), func(stream string) bool { return stream == pipe }))
}

func (s *State) signals(by context.Context, moved []string) {
	if len(moved) == 0 {
		return
	}
	close(s.changed)
	s.changed = make(chan struct{})
	s.Signals(by, moved)
}

func (s *State) Changes() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

func (s *State) Until(ctx context.Context, so func() bool) error {
	for {
		changed := s.Changes()
		if so() {
			return nil
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-changed:
		}
	}
}
