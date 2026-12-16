package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestStatusTextAgreesWithTheStateNotAFormerSummary(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	stale := `{"schemaVersion":3,"health":"ok","summary":"No routines enabled","entries":[]}`
	if err := os.WriteFile(a.Layout.RunStatus(), []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	out := mustCLI(t, a.Layout.Config(), "status")
	if strings.Contains(out, "No routines enabled") || !strings.Contains(out, "- no automations are installed yet") {
		t.Fatalf("status printed a summary an older scheduler left: %q", out)
	}
}
