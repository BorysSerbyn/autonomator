package cli

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

const SupportedSchemaVersion = 3

func RoutineEntry(s *contract.RunStatus, name string) *contract.RunStatusEntry {
	if s == nil {
		return nil
	}
	for i := range s.Routines {
		if s.Routines[i].Name == name {
			return &s.Routines[i]
		}
	}
	return nil
}

func InProgress(r *contract.RunStatusRun) bool {
	return r != nil && (r.Outcome == "running" || r.Outcome == "queued")
}

func DisplayTitle(n contract.ListedNotification) string {
	if n.Remote == "" {
		return n.Title
	}
	return n.Remote + ": " + n.Title
}
