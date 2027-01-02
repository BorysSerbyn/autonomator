package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

type takesWhatsItsOwn interface {
	thing
	toTakeIn() (what string, there bool)
}

type hasAFile interface {
	thing
	rewrote(looper.Write)
	itsWrites() *looper.NamedValue[int]
}

type ownFile struct {
	taken  looper.Value[fileTaken]
	writes looper.NamedValue[int]
}

type fileTaken struct {
	version string
	writes  int
	again   bool
	at      time.Time
}

func (f *ownFile) TakenIn() bool { return f.taken.Load() != nil }

func (f *ownFile) differsFrom(there string) bool {
	return f.isToTakeAgain() || f.taken.Load().version != there
}

func (f *ownFile) isToTakeAgain() bool {
	was := f.taken.Load()
	return was == nil || was.again || was.writes != f.written()
}

func (f *ownFile) written() int {
	if is := f.writes.Load(); is != nil {
		return *is
	}
	return 0
}

func (f *ownFile) itsWrites() *looper.NamedValue[int] { return &f.writes }

func (f *ownFile) rewrote(w looper.Write) { _ = f.writes.Holds(w, f.written()+1) }

func (f *ownFile) took(w looper.Write, version string, writes int, again bool) {
	f.taken.Store(w, &fileTaken{version, writes, again, time.Now()})
}

func takesItIn[T takesWhatsItsOwn](of T, d looper.Deed, take looper.Deciding[T], hears looper.FromState) {
	looper.Builder(of, d, func(on looper.Turn) (looper.Change[T], error) {
		if _, there := of.toTakeIn(); !there {
			return nil, nil
		}
		return take(on)
	}, hears)
}
