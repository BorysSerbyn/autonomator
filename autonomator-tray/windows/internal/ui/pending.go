package ui

type pendingAction struct {
	async  Async
	redraw func()

	action, label string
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

func (p *pendingAction) run(action, label string, work func() error, reload func(then func()), done func(error)) {
	p.action, p.label = action, label
	p.redraw()
	p.async(func() func() {
		err := work()
		return func() {
			if err != nil || reload == nil {
				p.end(err, done)
				return
			}
			reload(func() { p.end(nil, done) })
		}
	})
}

func (p *pendingAction) end(err error, done func(error)) {
	p.action, p.label = "", ""
	done(err)
	p.redraw()
}
