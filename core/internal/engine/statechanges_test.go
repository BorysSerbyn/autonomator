package engine

import "testing"

func TestNoClientSubmitsWhatOnlyTheDaemonRecords(t *testing.T) {
	for _, kind := range []string{"runStarts", "runEnds", "gapsCameDue", "catchUpEnded"} {
		if _, err := requestOf(map[string]any{"kind": kind, "fields": map[string]any{}}); err == nil {
			t.Errorf("the socket takes %s", kind)
		}
	}
	if _, err := requestOf(map[string]any{"kind": "settingChanged", "fields": map[string]any{"Key": "x"}}); err != nil {
		t.Fatalf("a command's change: %v", err)
	}
}
