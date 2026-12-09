package ui

func init() {
	PermissionPollEvery = 0
	PendingTimeout = 0
}

func release(p *pendingAction) {
	p.end()
	p.redraw()
}
