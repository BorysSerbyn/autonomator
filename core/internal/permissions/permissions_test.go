package permissions

import (
	"path/filepath"
	"testing"
	"time"
)

func TestState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "permissions.json")
	s, err := Load(path)
	if err != nil || s != nil || s.Of("notifications") != NotChecked {
		t.Fatalf("nothing recorded: %+v %v", s, err)
	}
	now := time.Now().Round(time.Second)
	if err := Update(path, func(s *State) {
		s.Requests = map[string]Request{"notifications": {At: now, Asked: true}}
	}); err != nil {
		t.Fatal(err)
	}
	if err := Update(path, func(s *State) {
		s.CheckedAt, s.Permissions = now, map[string]Status{"notifications": Granted, "camera": Missing}
	}); err != nil {
		t.Fatal(err)
	}
	s, err = Load(path)
	if err != nil || s.Of("notifications") != Granted || s.Of("camera") != Missing || s.Of("contacts") != NotChecked ||
		!s.CheckedAt.Equal(now) || !s.Requests["notifications"].Asked {
		t.Fatalf("%+v %v", s, err)
	}
	if !Missing.Blocks() || NotChecked.Blocks() || Unknown.Blocks() || Unsupported.Blocks() || Granted.Blocks() {
		t.Fatal("only missing keeps anything from running")
	}
}
