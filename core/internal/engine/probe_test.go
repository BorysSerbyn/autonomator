package engine

import (
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
)

func TestPermissionsCheckedInAFreshChild(t *testing.T) {
	found, err := checkInChild()
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != len(permissions.Names()) || found["camera"] != permissions.Missing || found["notifications"] != permissions.Granted {
		t.Fatalf("the child's answer: %v", found)
	}
}
