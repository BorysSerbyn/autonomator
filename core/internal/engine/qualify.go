package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Origin interface {
	Of(name *string)
}

func (v *LogsOutput) Qualify(o Origin) {
	o.Of(&v.Name)
	for i := range v.Runs {
		o.Of(&v.Runs[i])
	}
}

func (v *ClickOutput) Qualify(remote string) {
	v.Notification, v.Target = runstatus.Qualified(remote, v.Notification), notifications.OpenedFrom(remote, v.Target)
}
