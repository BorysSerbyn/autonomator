package engine

import (
	"context"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func TestABackendNotChosenIsSetupButNoneIsAChoice(t *testing.T) {
	a := testApp(t)
	setup := func() []string {
		t.Helper()
		top := &appNode{}
		top.state.Store(&coreState{})
		if err := readBackend(context.Background(), a, top); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range top.Problems() {
			if p.Setup {
				out = append(out, p.What.String())
			}
		}
		return out
	}
	if got := setup(); len(got) != 1 {
		t.Fatalf("nothing chosen: %v", got)
	}
	if _, err := (settings.Store{Path: a.Layout.Config()}).Set("llm.backend", "none"); err != nil {
		t.Fatal(err)
	}
	a.Reread()
	if got := setup(); len(got) != 0 {
		t.Fatalf("none chosen: %v", got)
	}
}
