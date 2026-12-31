package todo

import (
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

var kept = archive.Keep[Item]{While: func(Item) bool { return true }, OnDisk: true}

type List struct{ a *archive.Archive[Item] }

func Open(dir string) (List, error) {
	a, err := archive.Open(dir, kept)
	return List{a}, err
}

func Nowhere(why error) List { return List{archive.Nowhere[Item](why)} }

func (l List) Tells(says func()) { l.a.Tells(says) }

func (l List) Empty() bool { return l.a.Empty() }

func (l List) All() []Item { return l.a.Kept() }

func (l List) Waiting() []Item {
	return slices.DeleteFunc(l.a.Kept(), func(i Item) bool { return i.PassedOver })
}

func (l List) NewestForEvents() (Item, bool) {
	return l.a.Newest(func(i Item) bool { return i.Time == nil })
}

func (l List) Holds(o Item) bool {
	_, holds := l.a.Newest(func(i Item) bool { return i.HasAnyOf(o.WhatFor) })
	return holds
}

func (l List) Add(i Item) error {
	if i.IsOver() || l.Holds(i) {
		return nil
	}
	_, err := l.a.Append(i)
	return err
}

func (l List) Grow(i Item, ev occurrence.Observed) error {
	i.Events = append(slices.Clone(i.Events), ev)
	return l.a.Change(i)
}

func (l List) Passes(i Item, counts bool) error {
	if !counts {
		return l.a.Drop(i.id)
	}
	i.PassedOver = true
	return l.a.Change(i)
}

func (l List) Leaves(left Item) error {
	if left.IsOver() {
		return l.a.Drop(left.id)
	}
	return l.a.Change(left)
}

func (l List) Drop(items ...Item) error {
	var errs []error
	for _, i := range items {
		errs = append(errs, l.a.Drop(i.id))
	}
	return errors.Join(errs...)
}

func (l List) DropAll() error { return l.a.DropAll() }
