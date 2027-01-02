package looper

import "time"

type Deed struct {
	name, short string
	atMost      func() time.Duration
	isntWaited  bool
	pace        Pace
	note        any
}

func Does(what string) Deed { return Deed{name: what, short: what}.Within(time.Minute) }

func (d Deed) Shortly(what string) Deed {
	d.short = what
	return d
}

func (d Deed) Within(atMost time.Duration) Deed {
	return d.WithinWhat(func() time.Duration { return atMost })
}

func (d Deed) WithinWhat(atMost func() time.Duration) Deed {
	d.atMost = atMost
	return d
}

func (d Deed) InItsOwnTime() Deed {
	d.isntWaited = true
	return d
}

func (d Deed) Paced(p Pace) Deed {
	d.pace = p
	return d
}

func (d Deed) Noting(what any) Deed {
	d.note = what
	return d
}

type Pace struct {
	AtMostEvery time.Duration
	RetryAfter  time.Duration
}

func (p Pace) left(last time.Time) time.Duration {
	if p.AtMostEvery == 0 {
		return 0
	}
	return p.AtMostEvery - time.Since(last)
}
