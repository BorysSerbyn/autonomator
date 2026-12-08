package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRelayYAMLRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conf", "relay.yaml")
	c, err := Load(path)
	if err != nil || c.Listen != DefaultListen || len(c.Remotes) != 0 {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	c.Listen = "0.0.0.0:8470"
	c.Remotes["homelab"] = Remote{Destination: "me@homelab", Command: "/opt/my apps/autono"}
	c.Remotes["nas"] = Remote{Destination: "nas", Command: DefaultCommand}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("%+v %v", got, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", info.Mode())
	}
}

// Written by hand, a remote without a command runs autono; anything else
// is refused.
func TestRelayYAMLByHand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "relay.yaml")
	_ = os.WriteFile(path, []byte("# the relay\nlisten: 127.0.0.1:9000\nremotes:\n  homelab:\n    destination: me@homelab\n"), 0o600)
	c, err := Load(path)
	want := Config{Listen: "127.0.0.1:9000", Remotes: map[string]Remote{"homelab": {Destination: "me@homelab", Command: DefaultCommand}}}
	if err != nil || !reflect.DeepEqual(c, want) {
		t.Fatalf("%+v %v", c, err)
	}
	for _, bad := range []string{"listen 1", "port: 1", "remotes:\n  a:\n    user: x", "remotes:\n  a:\n    command: x",
		"remotes:\n  ../a:\n    destination: x"} {
		_ = os.WriteFile(path, []byte(bad), 0o600)
		if _, err := Load(path); err == nil {
			t.Errorf("%q loaded", bad)
		}
	}
}
