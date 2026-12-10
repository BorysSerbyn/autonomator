package engine_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestRecordsFromBeforeStreamsAreRead(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	now := time.Now()
	status := fmt.Sprintf(`{"schemaVersion": 2, "updatedAt": %q, "health": "error",
		"hooks": [{"name": "open", "enabled": true, "watcher": "cal", "watcherProblem": "cal is failing",
			"problem": "its stream cal is failing", "health": "error"}],
		"reasons": [{"watcher": "cal", "text": "cal is failing"}]}`, now.UTC().Format(time.RFC3339))
	for path, body := range map[string]string{
		a.Layout.RunStatus(): status,
		a.Layout.Red():       `["watcher:cal"]`,
		a.Layout.TemplateInstalls(): `{"schemaVersion": 1, "installs": {"cal": {"template": "personal/meetings", "kind": "watcher",
			"hash": "sha256:00", "installed": "sha256:00"}}}`,
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil || len(s.Hooks) != 1 || s.Hooks[0].Stream != "cal" || s.Hooks[0].StreamProblem != "cal is failing" ||
		len(s.Reasons) != 1 || s.Reasons[0].Stream != "cal" {
		t.Fatalf("run status from before: %+v %v", s, err)
	}
	a.NotifyTurnedRed(now)
	redNotifications(t, a, 0)
	f, err := installs.Store{Path: a.Layout.TemplateInstalls()}.Load()
	if err != nil || f.Installs["cal"].Kind != "stream" {
		t.Fatalf("an install from before: %+v %v", f, err)
	}
}
