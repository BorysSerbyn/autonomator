//go:build unix

package cli

import (
	"encoding/json"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func rowsCalled(rows []views.DependencyRow, called string) []views.DependencyRow {
	var out []views.DependencyRow
	for _, r := range rows {
		if r.Called == called {
			out = append(out, r)
		}
	}
	return out
}

func osAnswers(t *testing.T, found map[string]permissions.Status) {
	raw, err := json.Marshal(found)
	must(t, err)
	t.Setenv(osAnswersEnv, string(raw))
}

func followSilently(t *testing.T) {
	t.Helper()
	asked := engine.RemoteTransport
	swap(t, &engine.RemoteTransport, func(r config.RemoteCore, readOnly bool) serve.Transport {
		if readOnly {
			return silentRemote{}
		}
		return asked(r, readOnly)
	})
}

func (c *serveClient) status(t *testing.T) *runstatus.Status {
	t.Helper()
	for {
		var m remote.Message
		must(t, c.conn.Receive(&m))
		if m.Type == "status" {
			return m.Status
		}
	}
}
