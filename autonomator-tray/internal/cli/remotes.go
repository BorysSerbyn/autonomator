package cli

import "time"

// RemoteStatus is a remote in the run status.
type RemoteStatus struct {
	Name                  string     `json:"name"`
	State                 string     `json:"state"`
	Health                string     `json:"health"`
	LastSeen              *time.Time `json:"lastSeen,omitempty"`
	RowsRevision          int        `json:"rowsRevision"`
	NotificationsRevision int        `json:"notificationsRevision"`
}

// RemoteInfo is a remote as `remotes list --json` gives it.
type RemoteInfo struct {
	Name        string     `json:"name"`
	Destination string     `json:"destination"`
	Command     string     `json:"command"`
	State       string     `json:"state"`
	Version     string     `json:"version,omitempty"`
	Since       *time.Time `json:"since,omitempty"`
	LastSeen    *time.Time `json:"lastSeen,omitempty"`
	Problem     string     `json:"problem,omitempty"`
}

// RemoteAdded is `remotes add --json`.
type RemoteAdded struct {
	RemoteInfo
	AuthorizedKeys string `json:"authorizedKeys"`
}

// RemotesCheck is `remotes check --json`.
type RemotesCheck struct {
	Remotes      []RemoteInfo `json:"remotes"`
	AgentProblem string       `json:"agentProblem,omitempty"`
}

// Remote is a remote's entry in the status (nil: none).
func (s *RunStatus) Remote(name string) *RemoteStatus {
	if s == nil {
		return nil
	}
	for i := range s.Remotes {
		if s.Remotes[i].Name == name {
			return &s.Remotes[i]
		}
	}
	return nil
}

// RowsRevisions are each remote's rows revision.
func (s *RunStatus) RowsRevisions() map[string]int {
	if s == nil {
		return nil
	}
	out := map[string]int{}
	for _, r := range s.Remotes {
		out[r.Name] = r.RowsRevision
	}
	return out
}

// Remotes are the remotes (`remotes list`).
func (c CLI) Remotes() ([]RemoteInfo, error) {
	var out []RemoteInfo
	return out, c.call(&out, "remotes", "list")
}

// AddRemote adds a remote (`remotes add`); command "" is the default.
func (c CLI) AddRemote(name, destination, command string) (RemoteAdded, error) {
	args := []string{"remotes", "add", name, destination}
	if command != "" {
		args = append(args, "--command", command)
	}
	var out RemoteAdded
	return out, c.call(&out, args...)
}

// CheckRemotes connects to each remote now, or to those named (`remotes check`).
func (c CLI) CheckRemotes(names ...string) (RemotesCheck, error) {
	var out RemotesCheck
	return out, c.call(&out, append([]string{"remotes", "check"}, names...)...)
}

// RemoveRemote removes a remote (`remotes remove`).
func (c CLI) RemoveRemote(name string) error {
	_, err := c.Exec("remotes", "remove", name)
	return err
}
