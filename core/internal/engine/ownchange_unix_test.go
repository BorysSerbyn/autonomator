//go:build unix

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestEveryHookChangesOnlyItsOwnThing(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{"camera": permissions.Missing})
	was := product.Version
	t.Cleanup(func() { product.Version = was })
	product.Version = "2.1.0"
	a := testApp(t)
	if err := remote.Write(a.Layout.Remotes(), "homelab", remote.Address{Destination: "me@homelab", Command: "autono"}); err != nil {
		t.Fatal(err)
	}
	addPlugin(t, a, "cal", "command: \"false\"\n")
	addPlugin(t, a, "cal-work", "accountOf: cal\n")
	trustedProgram(t, a, "backup", "on: {stream: pings}\n", "true\n")
	trustedProgram(t, a, "leaves", "", "true\n")
	addStream(t, a, "mail", "executable: ./watch\nmode: live\n", "true\n")
	addApp(t, a, "bridge", "true\n", "true\n", true)
	g := loaded(a)
	_ = ranByHand(a, g.permissionSystem().checker)
	started, finished := time.Now().Add(-time.Minute), time.Now()
	writeFile(t, promptPath(a.Layout, "added", "Go.\n"), "Go.\n")
	writeFile(t, Plugins.file(a.Layout, "cal"), "command: \"true\"\n")
	if err := errors.Join(os.RemoveAll(filepath.Dir(Hooks.file(a.Layout, "leaves"))),
		atomicfile.WriteJSON(a.Layout.UpdateProgress(), update.Progress{Tag: "v2.1.0", StartedAt: started, UpdatedAt: finished, FinishedAt: &finished, Detached: true})); err != nil {
		t.Fatal(err)
	}
	moved := 0
	for range 2 {
		for n := range all[thing](g) {
			for _, h := range n.tendedBy().hooks {
				e := elementNamed(n, h.Name())
				if e == nil || e.Kind == runstatus.Actuator {
					continue
				}
				var err error
				if streams := g.withNothingFollowing(func() { err = ranByHand(a, h) }); len(streams) > 0 {
					moved++
				}
				if errors.As(err, new(state.NotItsOwn)) {
					t.Errorf("%s of %s: %v", h.Name(), n.Key(), err)
				}
			}
		}
		_ = errors.Join(g.appliesAndSettles(t.Context(), &everythingChanged{}), g.settle(t.Context()))
		long := time.Now().AddDate(-1, 0, 0)
		if left := g.automation("leaves"); left != nil {
			_ = g.writer.apply(&changeOf[*automation]{left, func(w state.Write, n *automation) error { return n.fileGone.Holds(w, long) }})
		}
	}
	if moved < 12 {
		t.Fatalf("the elements changed their things only %d times", moved)
	}
}
