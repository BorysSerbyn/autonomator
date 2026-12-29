package engine

import (
	"strings"
	"testing"
)

func TestHavingNoProviderIsSetupUnlessNoneIsNeeded(t *testing.T) {
	a := testApp(t)
	setup := func() []string {
		t.Helper()
		top := a.graph.backend()
		if err := sensedNow(a, a.graph.backend(), readBackend); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range verdictNow(top).Problems {
			if p.Setup {
				out = append(out, p.What.String())
			}
		}
		return out
	}
	if got := setup(); len(got) != 1 {
		t.Fatalf("nothing chosen: %v", got)
	}
	if _, err := asked(a).SetSetting("llm.needs-provider", "false"); err != nil {
		t.Fatal(err)
	}
	if got := setup(); len(got) != 0 {
		t.Fatalf("none needed: %v", got)
	}
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1"})
	if got := setup(); len(got) != 1 {
		t.Fatalf("one is set up, so needing none has no effect: %v", got)
	}
	if _, err := asked(a).SetEnabled(Providers, "mine", false); err != nil {
		t.Fatal(err)
	}
	if got := setup(); len(got) != 0 {
		t.Fatalf("the only one is disabled, and none is needed: %v", got)
	}
}

func TestABackendThatNoProviderCanBeIsFixedByChoosingAnother(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"api", "none"} {
		if _, why := a.connectionOf(name); why == nil || strings.Contains(why.Fix.String(), "providers add") || !strings.Contains(why.Fix.String(), "setup --backend") {
			t.Errorf("%s: %+v", name, why)
		}
	}
}
