package sequencer

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
)

type Topic struct{ From, What string }

const JustSubscribed = "just subscribed"

type subscriptions struct {
	hears     map[Hook][]Topic
	heardBy   map[Topic][]Hook
	putsOut   map[string]Hook
	steps     map[Hook]int
	newcomers [kinds][]newcomer
}

type newcomer struct {
	hook Hook
	to   []Topic
}

func (s *Sequencer) Subscribe(each map[Hook][]Topic) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hears == nil {
		s.subscriptions = subscriptions{map[Hook][]Topic{}, map[Topic][]Hook{}, map[string]Hook{}, map[Hook]int{}, [kinds][]newcomer{}}
	}
	were := make(map[Hook][]Topic, len(each))
	sources, newcomers := map[string]bool{}, s.newcomers
	for h, to := range each {
		was, to := s.hears[h], inOrder(to)
		more, less := without(to, was), without(was, to)
		were[h] = was
		s.hearsNow(h, to, more, less)
		if looksAtHowThingsAre[h.Kind()] && to != nil && (was == nil || len(more) > 0) {
			newcomers[h.Kind()] = append(newcomers[h.Kind()], newcomer{h, more})
		}
		for _, t := range slices.Concat(more, less) {
			sources[t.From] = true
		}
	}
	again, err := s.findsSteps(maps.Keys(each))
	if err != nil {
		for h, was := range were {
			is := s.hears[h]
			s.hearsNow(h, was, without(was, is), without(is, was))
		}
		_, _ = s.findsSteps(maps.Keys(each))
		return err
	}
	s.newcomers = newcomers
	s.knowsWhoHasYetToLook(were)
	for h := range again {
		if now := s.hooks[h.Name()]; now != nil && now.inLine && now.kind == Evaluator {
			s.waitsForItsTurn(now)
		}
	}
	maps.DeleteFunc(sources, func(from string, _ bool) bool { return s.putsOut[from] != nil })
	if s.Subscribed != nil {
		s.Subscribed(slices.Collect(maps.Keys(sources)))
	}
	return nil
}

var looksAtHowThingsAre = [kinds]bool{Builder: true, Unawaited: true, Controller: true, Evaluator: true, Actuator: true}

func (t Topic) compare(with Topic) int {
	return cmp.Or(strings.Compare(t.From, with.From), strings.Compare(t.What, with.What))
}

func inOrder(topics []Topic) []Topic {
	topics = slices.Clone(topics)
	slices.SortFunc(topics, Topic.compare)
	return slices.Compact(topics)
}

func without(all, those []Topic) (left []Topic) {
	for _, t := range all {
		for len(those) > 0 && those[0].compare(t) < 0 {
			those = those[1:]
		}
		if len(those) == 0 || those[0] != t {
			left = append(left, t)
		}
	}
	return left
}

func (s *Sequencer) hearsNow(h Hook, to, more, less []Topic) {
	for _, t := range less {
		if s.heardBy[t] = slices.DeleteFunc(s.heardBy[t], func(has Hook) bool { return has == h }); len(s.heardBy[t]) == 0 {
			delete(s.heardBy, t)
		}
	}
	for _, t := range more {
		s.heardBy[t] = append(s.heardBy[t], h)
	}
	if to != nil {
		s.hears[h] = to
	} else {
		delete(s.hears, h)
	}
	switch {
	case !isInAPipe(h):
	case to != nil:
		s.putsOut[h.Name()] = h
	case s.putsOut[h.Name()] == h:
		delete(s.putsOut, h.Name())
	}
}

func isInAPipe(h Hook) bool { return h.Kind() == Stream || h.Kind() == Evaluator }

func (s *Sequencer) findsSteps(moved iter.Seq[Hook]) (again map[Hook]bool, err error) {
	again = map[Hook]bool{}
	var above func(h Hook)
	above = func(h Hook) {
		if again[h] || !isInAPipe(h) {
			return
		}
		again[h] = true
		delete(s.steps, h)
		for _, to := range s.heardBy[Topic{From: h.Name()}] {
			above(to)
		}
	}
	for h := range moved {
		above(h)
	}
	for h := range again {
		if s.hears[h] == nil {
			continue
		}
		if _, err := s.findsStep(h); err != nil {
			return nil, err
		}
	}
	return again, nil
}

const underway = -1

func (s *Sequencer) findsStep(h Hook) (step int, err error) {
	if at, known := s.steps[h]; at == underway {
		return 0, fmt.Errorf("%s listens to itself, through what it listens to", h.Name())
	} else if known {
		return at, nil
	}
	s.steps[h] = underway
	for _, t := range s.hears[h] {
		below := s.putsOut[t.From]
		if h.Kind() == Stream && (below == nil || below.Kind() != Evaluator) {
			return 0, fmt.Errorf("%s is a stream, so it can't listen to %s", h.Name(), t.From)
		}
		if below != nil {
			of, err := s.findsStep(below)
			if err != nil {
				return 0, err
			}
			step = max(step, of)
		}
	}
	if h.Kind() == Evaluator {
		step++
	}
	s.steps[h] = step
	return step, nil
}

func (s *Sequencer) hearing(ev Event, kind Kind) iter.Seq[Hook] {
	return func(yield func(Hook) bool) {
		for t := range topicsOf(ev) {
			for _, h := range s.heardBy[t] {
				if h.Kind() == kind && !yield(h) {
					return
				}
			}
		}
	}
}

func (s *Sequencer) kindsThatHear(ev Event) iter.Seq[Kind] {
	return func(yield func(Kind) bool) {
		var hear [kinds]bool
		for t := range topicsOf(ev) {
			for _, h := range s.heardBy[t] {
				hear[h.Kind()] = true
			}
		}
		for kind := Builder; kind < kinds; kind++ {
			if (hear[kind] || ev.Stream != s.Changes && s.left(Builder)) && !yield(kind) {
				return
			}
		}
	}
}

func topicsOf(ev Event) iter.Seq[Topic] {
	return func(yield func(Topic) bool) {
		if yield(Topic{From: ev.Stream}) && ev.About != "" {
			yield(Topic{ev.Stream, ev.About})
		}
	}
}

func (s *Sequencer) anEvaluatorHears(t Topic) bool {
	return slices.ContainsFunc(s.heardBy[t], func(h Hook) bool { return h.Kind() == Evaluator })
}

func (s *Sequencer) Subscribers(that func(h Hook) bool) (out []Hook) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h := range s.hears {
		if that(h) {
			out = append(out, h)
		}
	}
	return out
}

func (s *Sequencer) WhatAPipeHears(hook string) []Topic {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hears[s.putsOut[hook]]
}

func (s *Sequencer) HearsAlready(h Hook, these []Topic) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	is := s.hears[h]
	return (is == nil) == (these == nil) && slices.Equal(is, inOrder(these))
}

func (s *Sequencer) WhoHears(source string) []Hook {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.heardBy[Topic{From: source}])
}

func (s *Sequencer) Step(h Hook) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.steps[h]
}
