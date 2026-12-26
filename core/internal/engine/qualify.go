package engine

import "github.com/BorysSerbyn/autonomator/core/internal/runstatus"

func (v *LogsOutput) Qualify(remote string) {
	v.Name = runstatus.Qualified(remote, v.Name)
	for i, run := range v.Runs {
		v.Runs[i] = runstatus.Qualified(remote, run)
	}
}

func (v *ClickOutput) Qualify(remote string) {
	v.Notification, v.Target = runstatus.Qualified(remote, v.Notification), v.OnRemote(remote)
}
