package engine

import (
	"os"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

func TestANotificationWrittenByAnOlderVersionStillLists(t *testing.T) {
	a := testApp(t)
	old := `{"schemaVersion":1,"notifications":[` +
		`{"id":"20261213T075430-21a876eff9b6787f","at":"2026-12-13T02:54:30Z","source":"","title":"Autonomator updated to 7.0.0","body":"Installed automatically.","action":""},` +
		`{"id":"20261213T075431-aaaaaaaaaaaaaaaa","at":"2026-12-13T02:54:31Z","source":"run","title":"later","action":"show-something-new","url":"https://example.com/x"},` +
		`{"id":"20261213T075432-bbbbbbbbbbbbbbbb","at":"2026-12-13T02:54:32Z","source":"run","title":"a file","action":"open-url","url":"file:///etc/passwd"},` +
		`{"id":"20261213T075433-cccccccccccccccc","at":"2026-12-13T02:54:33Z","source":"run","title":"no hook","action":"show-run","run":"r1"},` +
		`{"id":"20261213T075434-dddddddddddddddd","at":"2026-12-13T02:54:34Z","source":"system","title":"","says":{"parts":[{"text":"standup failed"}]},"bodySays":{"parts":[{"text":"It exited 1"}]},"action":"show-app"}]}`
	if err := os.WriteFile(a.Layout.Notifications(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := a.ListNotifications([]string{""}, notifications.Filter{}, 0)
	if err != nil || len(list) != 5 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, n := range list {
		if n.Title == "" {
			t.Errorf("a blank title: %+v", n)
		}
		switch n.Title {
		case "Autonomator updated to 7.0.0":
			if n.Action != "show-app" || n.Source != notifications.SourceSystem {
				t.Errorf("the old one: action %q, source %q", n.Action, n.Source)
			}
		case "a file", "no hook":
			if n.Action != "show-app" {
				t.Errorf("%s: action %q", n.Title, n.Action)
			}
		case "standup failed":
			if n.Body != "It exited 1" {
				t.Errorf("its words: %+v", n)
			}
		case "later":
			if n.Action != "open-url" || n.Source != notifications.SourceRun {
				t.Errorf("the unknown action: %q, source %q", n.Action, n.Source)
			}
		}
	}
	if c, err := a.Click("20261213T075433-cccccccccccccccc", time.Now()); err != nil || c.Action != "show-app" {
		t.Errorf("a click on a run with no routine: %+v %v", c, err)
	}
}
