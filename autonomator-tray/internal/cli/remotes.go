package cli

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

func RemoteEntry(s *contract.RunStatus, name string) *contract.RunStatusRemote {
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

func RowsRevisions(s *contract.RunStatus) map[string]int {
	if s == nil {
		return nil
	}
	out := map[string]int{}
	for _, r := range s.Remotes {
		out[r.Name] = r.RowsRevision
	}
	return out
}

func (c CLI) Remotes() ([]contract.RunStatusRemote, error) {
	var out []contract.RunStatusRemote
	return out, c.call(&out, "remotes", "list")
}

func (c CLI) AddRemote(name, destination, command string) (contract.RemoteAdded, error) {
	args := []string{"remotes", "add", name, destination}
	if command != "" {
		args = append(args, "--command", command)
	}
	var out contract.RemoteAdded
	return out, c.call(&out, args...)
}

func (c CLI) CheckRemotes(names ...string) (contract.RemotesCheck, error) {
	var out contract.RemotesCheck
	return out, c.call(&out, append([]string{"remotes", "check"}, names...)...)
}

func (c CLI) RemoveRemote(name string) error {
	_, err := c.Exec("remotes", "remove", name)
	return err
}
