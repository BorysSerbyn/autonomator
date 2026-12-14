package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

func TestProxies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "relay.yaml")
	c, _ := Load(path)
	if got, err := c.TrustedProxies(); err != nil || len(got) != 2 || got[0].String() != "127.0.0.0/8" {
		t.Fatalf("default %v %v", got, err)
	}
	_ = os.WriteFile(path, []byte("proxies: [172.16.0.0/12, 10.0.0.1, \"fd00::/8\"]\n"), 0o600)
	c, err := Load(path)
	got, _ := c.TrustedProxies()
	if err != nil || len(got) != 3 || got[1].String() != "10.0.0.1/32" {
		t.Fatalf("%v %v", got, err)
	}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	if again, _ := Load(path); len(again.Proxies) != 3 {
		t.Fatalf("not kept: %+v", again)
	}
	_ = os.WriteFile(path, []byte("proxies: [docker]\n"), 0o600)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), `"docker" isn't an address or a CIDR`) {
		t.Fatalf("%v", err)
	}
}

func TestPushAndUpdateSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "relay.yaml")
	c, _ := Load(path)
	if !c.Pushing() || c.Heartbeat != "" || !c.AutoUpdating() {
		t.Fatalf("defaults: %+v", c)
	}
	_ = os.WriteFile(path, []byte("push: false\nheartbeat-url: https://hc.example/ping/abc\nauto-update: false\n"), 0o600)
	c, err := Load(path)
	if err != nil || c.Pushing() || c.Heartbeat != "https://hc.example/ping/abc" || c.AutoUpdating() {
		t.Fatalf("%+v %v", c, err)
	}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	if again, _ := Load(path); again.Pushing() || again.Heartbeat != c.Heartbeat || again.AutoUpdating() {
		t.Fatalf("not kept: %+v", again)
	}
	_ = os.WriteFile(path, []byte("push: true\n"), 0o600)
	if c, _ := Load(path); !c.Pushing() {
		t.Fatal("push: true isn't pushing")
	}
	_ = os.WriteFile(path, []byte("heartbeat-url: ftp://hc.example\n"), 0o600)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "heartbeat-url") {
		t.Fatalf("%v", err)
	}
}
