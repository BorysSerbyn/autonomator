package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type RunAsked struct {
	Name   string               `json:"name"`
	DryRun bool                 `json:"dryRun,omitempty"`
	Event  *occurrence.Observed `json:"event,omitempty"`
	Detach bool                 `json:"detach,omitempty"`
	Extra  string               `json:"extra,omitempty"`
}

type connLog struct{ conn *serve.Conn }

func (l connLog) Write(p []byte) (int, error) {
	if err := l.conn.Send(remote.Message{Type: "log", Log: string(p)}); err != nil {
		return 0, err
	}
	return len(p), nil
}

type Stopped struct {
	Outcome runstatus.Outcome `json:"outcome"`
	Reason  string            `json:"reason,omitempty"`
}
