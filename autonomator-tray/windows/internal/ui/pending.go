package ui

import "time"

var PendingTimeout = 30 * time.Second

type pendingAction struct {
	async  Async
	redraw func()

	action, label string
	until         func() bool
	token         int
}

func newPendingAction(async Async, redraw func()) *pendingAction {
	return &pendingAction{async: async, redraw: redraw}
}

func (p *pendingAction) busy() bool { return p.action != "" }

func (p *pendingAction) title(title string, actions ...string) string {
	for _, a := range actions {
		if p.action == a {
			return p.label
		}
	}
	return title
}

func (p *pendingAction) run(action, label string, until func() bool, work func() error, done func(error)) {
	p.token++
	mine := p.token
	p.action, p.label, p.until = action, label, nil
	p.redraw()
	p.async(func() func() {
		err := work()
		return func() {
			if mine == p.token {
				if err != nil || until == nil {
					p.end()
				} else {
					p.until = until
					p.settle()
					if p.busy() {
						p.expire(mine)
					}
				}
			}
			done(err)
			p.redraw()
		}
	})
}

func (p *pendingAction) expire(mine int) {
	if PendingTimeout <= 0 {
		return
	}
	p.async(func() func() {
		time.Sleep(PendingTimeout)
		return func() {
			if p.token == mine {
				p.end()
				p.redraw()
			}
		}
	})
}

func (p *pendingAction) settle() {
	if p.until != nil && p.until() {
		p.end()
	}
}

func (p *pendingAction) end() {
	p.action, p.label, p.until = "", "", nil
	p.token++
}
