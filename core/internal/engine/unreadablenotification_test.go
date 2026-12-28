package engine

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestANotificationWrittenByAnOlderVersionStillLists(t *testing.T) {
	a := testApp(t)
	old := `{"schemaVersion":1,"notifications":[` +
		`{"id":"20261213T075430-21a876eff9b6787f","at":"2026-12-13T02:54:30Z","source":"","title":"Autonomator updated to 7.0.0","body":"Installed automatically.","action":""},` +
		`{"id":"20261213T075431-aaaaaaaaaaaaaaaa","at":"2026-12-13T02:54:31Z","source":"run","title":"later","action":"show-something-new","url":"https://example.com/x"},` +
		`{"id":"20261213T075432-bbbbbbbbbbbbbbbb","at":"2026-12-13T02:54:32Z","source":"run","title":"a file","action":"open-url","url":"file:///etc/passwd"},` +
		`{"id":"20261213T075433-cccccccccccccccc","at":"2026-12-13T02:54:33Z","source":"run","title":"no hook","action":"show-run","run":"r1"}]}`
	var f struct {
		Notifications []formerNotification `json:"notifications"`
	}
	if err := json.Unmarshal([]byte(old), &f); err != nil {
		t.Fatal(err)
	}
	if err := moveToTheTool(a.graph, f.Notifications); err != nil {
		t.Fatal(err)
	}
	restarted(a)
	list, err := asked(a).ListNotifications(runstatus.Whose{Own: true}, notifications.Filter{}, 0)
	if err != nil || len(list) != 4 {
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
		case "later":
			if n.Action != "open-url" || n.Source != notifications.SourceRun {
				t.Errorf("the unknown action: %q, source %q", n.Action, n.Source)
			}
		}
	}
	noHook := list[slices.IndexFunc(list, func(n notifications.ListedNotification) bool { return n.Title == "no hook" })]
	if c, err := asked(a).Click(noHook.ID); err != nil || c.Action != "show-app" {
		t.Errorf("a click on a run with no routine: %+v %v", c, err)
	}
}
