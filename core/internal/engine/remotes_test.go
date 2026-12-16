package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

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

func TestARemoteThatCantBeReachedSaysWhyAndHowToLook(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"homelab", "pi"} {
		if err := config.SetRemote(a.Layout.Config(), name, config.RemoteCore{Destination: "me@" + name, Command: "autono"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := atomicfile.Write(a.Layout.SSHAgentProblem(), []byte("no agent")); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := runstatus.SetRemotes(a.Layout.RunFacts(), []runstatus.Remote{
		{Name: "homelab", State: runstatus.RemoteUnreachable, Since: now, Problem: "timed out"},
		{Name: "pi", State: runstatus.RemoteConnected, Since: now, SchedulerAlive: true, Health: runstatus.HealthOK},
	}); err != nil {
		t.Fatal(err)
	}
	reasons := judgedStatus(t, reloaded(t, a), now).Reasons
	if !slices.ContainsFunc(reasons, func(r runstatus.Reason) bool {
		return strings.HasPrefix(r.Text, "homelab can't be reached (since ") && strings.HasSuffix(r.Text, "): timed out") &&
			strings.HasPrefix(r.Detail, "no agent; run `ssh me@homelab` yourself")
	}) || slices.ContainsFunc(reasons, func(r runstatus.Reason) bool { return r.Remote == "pi" || strings.HasPrefix(r.Text, "pi") }) {
		t.Fatalf("%+v", reasons)
	}
}
