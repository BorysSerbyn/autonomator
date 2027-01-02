package state

type (
	Stored[Reads, Changes any]      struct{ stored[Reads, Changes] }
	NamedStored[Reads, Changes any] struct{ stored[Reads, Changes] }
)

type stored[Reads, Changes any] struct {
	reads   Reads
	changes Changes
	streams []string
	of      *owner
}

func (s *Stored[Reads, Changes]) belongs(of *owner, called string) {
	s.streams, s.of = []string{PartOf(of.thing, called), of.thing}, of
}

func (s *NamedStored[Reads, Changes]) belongs(of *owner, called string) {
	s.streams, s.of = []string{PartOf(of.thing, called)}, of
}

func (s *stored[Reads, Changes]) Starts(reads Reads, changes Changes) {
	if s.of != nil {
		panic(s.streams[0] + " is kept already: what it starts from is set before that")
	}
	s.reads, s.changes = reads, changes
}

func (s *stored[Reads, Changes]) Read() Reads { return s.reads }

func (s *stored[Reads, Changes]) Change(w Write, change func(Changes) error) error {
	if s.of != nil && !w.mayChange(s.streams[0], s.of) {
		return w.in.refused
	}
	return change(s.changes)
}

func (s *stored[Reads, Changes]) Moved() {
	if s.of != nil {
		s.of.state.Moved(s.streams...)
	}
}
