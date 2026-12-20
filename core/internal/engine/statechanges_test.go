package engine

import "testing"

func TestNoClientSubmitsWhatOnlyTheDaemonRecords(t *testing.T) {
	for _, kind := range []string{"ranRun", "ranEnded", "wokeUp", "gapsCameDue", "caughtUp", "appRead", "permissionAsked"} {
		if _, err := requestOf(map[string]any{"kind": kind, "fields": map[string]any{}}); err == nil {
			t.Errorf("the socket takes %s", kind)
		}
	}
	if _, err := requestOf(map[string]any{"kind": "settingChanged", "fields": map[string]any{"Key": "x"}}); err != nil {
		t.Fatalf("a command's change: %v", err)
	}
}
