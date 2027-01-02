package evaluating

type Trigger struct {
	Piece  string
	Output Heard
}

func (t Trigger) Name() string {
	if t.Output != nil {
		return t.Output.Name()
	}
	return t.Piece
}

type Input[V any] interface {
	triggered
	Given(look *Look) (is V, known bool)
}

type Look struct{ seen map[Heard]any }

func Now[V any](of Input[V]) V {
	is, _ := of.Given(&Look{})
	return is
}

type state[V any] struct {
	piece string
	reads func() V
}

func State[V any](piece string, reads func() V) Input[V] { return state[V]{piece, reads} }

func (s state[V]) Triggers() []Trigger { return []Trigger{{Piece: s.piece}} }

func (state[V]) RestsOn() []Trigger { return nil }

func (s state[V]) Given(*Look) (V, bool) { return s.reads(), true }

type fixed[V any] struct{ is V }

func Fixed[V any](is V) Input[V] { return fixed[V]{is} }

func (fixed[V]) Triggers() []Trigger { return nil }

func (fixed[V]) RestsOn() []Trigger { return nil }

func (f fixed[V]) Given(*Look) (V, bool) { return f.is, true }

type each[K, V any] struct {
	along Input[K]
	of    func(K) []Input[V]
}

func Each[K, V any](along Input[K], of func(K) []Input[V]) Input[[]V] { return each[K, V]{along, of} }

func (e each[K, V]) Triggers() []Trigger {
	all := e.along.Triggers()
	for _, in := range e.now() {
		all = append(all, in.Triggers()...)
	}
	return all
}

func (e each[K, V]) RestsOn() []Trigger {
	all := append(e.along.Triggers(), e.along.RestsOn()...)
	for _, in := range e.now() {
		all = append(all, in.RestsOn()...)
	}
	return all
}

func (e each[K, V]) now() []Input[V] {
	along, known := e.along.Given(nil)
	if !known {
		return nil
	}
	return e.of(along)
}

func (e each[K, V]) Given(look *Look) (all []V, known bool) {
	along, known := e.along.Given(look)
	if !known {
		return nil, false
	}
	for _, in := range e.of(along) {
		is, known := in.Given(look)
		if !known {
			return nil, false
		}
		all = append(all, is)
	}
	return all, true
}
