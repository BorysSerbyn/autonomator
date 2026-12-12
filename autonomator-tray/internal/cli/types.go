package cli

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

const SupportedSchemaVersion = 2

func RoutineEntry(s *contract.RunStatus, name string) *contract.RunStatusRoutine {
	if s == nil {
		return nil
	}
	return entry(s.Routines, name)
}

func HookEntry(s *contract.RunStatus, name string) *contract.RunStatusRoutine {
	if s == nil {
		return nil
	}
	return entry(s.Hooks, name)
}

func entry(list []contract.RunStatusRoutine, name string) *contract.RunStatusRoutine {
	for i := range list {
		if list[i].Name == name {
			return &list[i]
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
