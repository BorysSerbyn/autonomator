package secrets

import "testing"

func TestAnyPathCanNameAKeychainService(t *testing.T) {
	seen := map[string]string{}
	for _, name := range []string{"dev.autono", `dev.autono /a"b/config.yaml`, "dev.autono /a%22b/config.yaml", `dev.autono /a\b/config.yaml`, "dev.autono /a\nb/config.yaml"} {
		service := Keychain{Service: name}.service()
		quote(service)
		if other, taken := seen[service]; taken {
			t.Errorf("%q and %q are one service", name, other)
		}
		seen[service] = name
	}
	if seen["dev.autono"] == "" {
		t.Error("the usual config file's service changed its name")
	}
}
