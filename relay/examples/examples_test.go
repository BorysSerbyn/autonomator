// Package examples holds the ways to run the relay; its test checks the
// confinement each one promises.
package examples

import (
	"os"
	"strings"
	"testing"
)

func has(t *testing.T, file string, lines ...string) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines {
		if !strings.Contains("\n"+string(b), "\n"+line) {
			t.Errorf("%s: no %q", file, line)
		}
	}
}

func TestTheExamplesConfineTheRelay(t *testing.T) {
	has(t, "autono-relay.service", "DynamicUser=yes", "NoNewPrivileges=yes", "ProtectSystem=strict", "ProtectHome=yes",
		"PrivateTmp=yes", "PrivateDevices=yes", "CapabilityBoundingSet=\n", "RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX",
		"SystemCallFilter=@system-service", "MemoryDenyWriteExecute=yes", "UMask=0077", "StateDirectory=autono-relay", "Environment=TZ=",
		"ExecStart=/usr/local/bin/autono-relay serve --config %d --state %S/autono-relay")
	has(t, "Dockerfile", "USER relay", "ENV XDG_CONFIG_HOME=/etc XDG_STATE_HOME=/var/lib TZ=", `CMD ["serve"]`)
	has(t, "compose.yaml", "  read_only: true", "  cap_drop: [ALL]", "    TZ: ", "    - ./config:/etc/autono-relay:ro",
		"    - state:/var/lib/autono-relay", `    ports: ["127.0.0.1:8470:8470"]`)
}
