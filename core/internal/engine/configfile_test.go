package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAConfigFileThatCantBeReadIsAnErrorOnIt(t *testing.T) {
	a := testApp(t)
	writeFile(t, a.Layout.Config(), "settings: [\n")
	if err := a.graph.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := judgedStatus(t, a, time.Now())
	if !slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool {
		return strings.HasPrefix(r.Text, "the config file can't be read: ") && r.Health == runstatus.HealthError
	}) {
		t.Fatalf("%+v", s.Reaching())
	}
	writeFile(t, a.Layout.Config(), "settings: {}\n")
	if err := a.graph.settle(t.Context()); err != nil || len(verdictNow(a.graph.config()).Problems) > 0 {
		t.Fatalf("mended, still: %v %+v", err, verdictNow(a.graph.config()).Problems)
	}
}
