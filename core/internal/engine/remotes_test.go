package engine

import "testing"

func TestAuthorizedKeys(t *testing.T) {
	for _, c := range []struct{ executable, command, want string }{
		{"/home/me/.local/bin/autono", "autono", `restrict,command="/home/me/.local/bin/autono serve"`},
		{"/opt/my apps/autono", "autono", `restrict,command="'/opt/my apps/autono' serve"`},
		{`/opt/say"hi"/autono`, "autono", `restrict,command="'/opt/say\"hi\"/autono' serve"`},
		{`/opt/back\slash/autono`, "autono", `restrict,command="'/opt/back\slash/autono' serve"`},
		{"bin/autono", "~/bin/autono", `restrict,command="~/bin/autono serve"`},
		{"", "autono", `restrict,command="autono serve"`},
	} {
		if got := authorizedKeys(c.executable, c.command); got != c.want {
			t.Errorf("%q: %s, want %s", c.executable, got, c.want)
		}
	}
}
