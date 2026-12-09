package engine

import (
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
)

func TestPermissionsCheckedInAFreshChild(t *testing.T) {
	found := checkInChild()
	if len(found) != len(permissions.Names()) || found["camera"] != permissions.Missing || found["notifications"] != permissions.Granted {
		t.Fatalf("the child's answer: %v", found)
	}
}
