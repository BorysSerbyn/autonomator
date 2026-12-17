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
