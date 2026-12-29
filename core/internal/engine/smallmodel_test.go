package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

func TestAPromptWhoseNothingToDoASmallModelCantReportIsWarnedAbout(t *testing.T) {
	a := testApp(t)
	const cases = "autonomator.outcome: {done: Done, nothingToDo: [Nothing new]}\n"
	writePrompt(t, a, "plain", cases)
	writePrompt(t, a, "shaped", cases+"output: {schema: {news: string}}\n")
	warned := func(name string) bool {
		t.Helper()
		def, _ := a.InstalledAutomation(name)
		return slices.ContainsFunc(a.Assess(def).found, func(p problem.Problem) bool { return strings.Contains(p.What.String(), "recorded as done") })
	}
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1"})
	for _, tc := range []struct {
		context      string
		plain, shape bool
	}{{"0", false, false}, {"4096", true, false}, {"128000", false, false}} {
		for key, value := range map[string]string{"llm.backend": "mine", "providers.mine.context": tc.context} {
			if _, err := asked(a).SetSetting(key, value); err != nil {
				t.Fatal(err)
			}
		}
		if err := sensedNow(a, a.graph.backend(), readBackend); err != nil {
			t.Fatal(err)
		}
		told(t, a)
		if warned("plain") != tc.plain || warned("shaped") != tc.shape {
			t.Errorf("context %s: warned about plain %v, shaped %v", tc.context, warned("plain"), warned("shaped"))
		}
	}
}
