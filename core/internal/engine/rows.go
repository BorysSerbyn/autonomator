package engine

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const betweenLists = time.Second

type RowsWithRemotes[T any] struct {
	Listed[*T]
	Remotes []Followed `json:"remotes,omitempty"`
	Day     time.Time  `json:"day"`
}

func (r *RowsWithRemotes[T]) part(of runstatus.Whose) (*RowsWithRemotes[T], error) {
	is := &RowsWithRemotes[T]{Day: r.Day}
	if of.Includes("") {
		is.Listed = r.Listed
	}
	for _, f := range r.Remotes {
		if of.Includes(f.Name) {
			is.Remotes = append(is.Remotes, f)
		}
	}
	if of.Remote != "" && len(is.Remotes) == 0 {
		return nil, noRemote(of.Remote)
	}
	return is, nil
}

func noRemote(name string) error { return fmt.Errorf("no remote %q", name) }

type row[T any] struct {
	is     *T
	broken *installation.Broken
	hears  *automations.On
	uses   string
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
