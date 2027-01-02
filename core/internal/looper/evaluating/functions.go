package evaluating

type Function[Out any] struct {
	ins   []triggered
	given func(look *Look) (Out, bool)
}

func (f Function[Out]) Triggers() (all []Trigger) {
	for _, in := range f.ins {
		all = append(all, in.Triggers()...)
	}
	return all
}

func (f Function[Out]) RestsOn() (all []Trigger) {
	for _, in := range f.ins {
		all = append(all, in.RestsOn()...)
	}
	return all
}

func (f Function[Out]) Given(look *Look) (Out, bool) { return f.given(look) }

type triggered interface {
	Triggers() []Trigger
	RestsOn() []Trigger
}

type taking struct {
	look  *Look
	known bool
}

func take[V any](t *taking, in Input[V]) (is V) {
	if t.known {
		is, t.known = in.Given(t.look)
	}
	return is
}

func function[Out any](works func(t *taking) func() Out, ins ...triggered) Function[Out] {
	return Function[Out]{ins, func(look *Look) (out Out, known bool) {
		t := &taking{look, true}
		if work := works(t); t.known {
			return work(), true
		}
		return out, false
	}}
}

func Of1[A, Out any](a Input[A], f func(A) Out) Function[Out] {
	return function(func(t *taking) func() Out {
		a := take(t, a)
		return func() Out { return f(a) }
	}, a)
}

func Of2[A, B, Out any](a Input[A], b Input[B], f func(A, B) Out) Function[Out] {
	return function(func(t *taking) func() Out {
		a, b := take(t, a), take(t, b)
		return func() Out { return f(a, b) }
	}, a, b)
}

func Of3[A, B, C, Out any](a Input[A], b Input[B], c Input[C], f func(A, B, C) Out) Function[Out] {
	return function(func(t *taking) func() Out {
		a, b, c := take(t, a), take(t, b), take(t, c)
		return func() Out { return f(a, b, c) }
	}, a, b, c)
}

func Of4[A, B, C, D, Out any](a Input[A], b Input[B], c Input[C], d Input[D], f func(A, B, C, D) Out) Function[Out] {
	return function(func(t *taking) func() Out {
		a, b, c, d := take(t, a), take(t, b), take(t, c), take(t, d)
		return func() Out { return f(a, b, c, d) }
	}, a, b, c, d)
}

func Of5[A, B, C, D, E, Out any](a Input[A], b Input[B], c Input[C], d Input[D], e Input[E], f func(A, B, C, D, E) Out) Function[Out] {
	return function(func(t *taking) func() Out {
		a, b, c, d, e := take(t, a), take(t, b), take(t, c), take(t, d), take(t, e)
		return func() Out { return f(a, b, c, d, e) }
	}, a, b, c, d, e)
}

func Of6[A, B, C, D, E, F, Out any](a Input[A], b Input[B], c Input[C], d Input[D], e Input[E], g Input[F], f func(A, B, C, D, E, F) Out) Function[Out] {
	return function(func(t *taking) func() Out {
		a, b, c, d, e, g := take(t, a), take(t, b), take(t, c), take(t, d), take(t, e), take(t, g)
		return func() Out { return f(a, b, c, d, e, g) }
	}, a, b, c, d, e, g)
}
