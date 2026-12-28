package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
)

const betweenLists = time.Second

type ListOf struct {
	Own    bool   `json:"own,omitempty"`
	Remote string `json:"remote,omitempty"`
}

type RowsWithRemotes[T any] struct {
	Listed[*T]
	Remotes []Followed `json:"remotes,omitempty"`
	Day     time.Time  `json:"day"`
}

func (r *RowsWithRemotes[T]) part(of ListOf) (*RowsWithRemotes[T], error) {
	is := *r
	if of.Own {
		is.Remotes = nil
	}
	if of.Remote != "" {
		is.Listed = Listed[*T]{}
		is.Remotes = slices.DeleteFunc(slices.Clone(r.Remotes), func(f Followed) bool { return f.Name != of.Remote })
	}
	return &is, nil
}

type row[T any] struct {
	is     *T
	broken *installation.Broken
	hears  *automations.On
}

type listsOfTheApp struct {
	hookRows   *evaluating.Output[*RowsWithRemotes[HookFacts]]
	streamRows *evaluating.Output[*RowsWithRemotes[StreamFacts]]
}

func listing[T any](rows []row[T], remotes []Followed, day time.Time) *RowsWithRemotes[T] {
	out := &RowsWithRemotes[T]{Listed: Listed[*T]{Rows: []*T{}}, Remotes: remotes, Day: day}
	for _, r := range rows {
		if r.is != nil {
			out.Rows = append(out.Rows, r.is)
		}
		if r.broken != nil {
			out.Broken = append(out.Broken, *r.broken)
		}
	}
	return out
}
