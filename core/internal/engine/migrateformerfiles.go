package engine

func (l Layout) formerStreamState() string   { return l.in("stream-state.json") }
func (l Layout) formerRunStatus() string     { return l.in("run-status.json") }
func (l Layout) formerRunFacts() string      { return l.in("run-facts.json") }
func (l Layout) formerStatuses() string      { return l.in("statuses.json") }
func (l Layout) formerNotifications() string { return l.in("notifications.json") }
func (l Layout) formerTrust() string         { return l.in("trust.json") }
func (l Layout) formerUnmet() string         { return l.in("unmet.json") }
func (l Layout) formerRemoteNotifications(name string) string {
	return l.in("remotes", name+".notifications.json")
}
