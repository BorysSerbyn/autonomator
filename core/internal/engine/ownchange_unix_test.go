//go:build unix

package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAnElementChangesOnlyItsOwnThing(t *testing.T) {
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
	var changed []string
	g.writer.onceWritten(func(_ context.Context, said []change) func(context.Context) error {
		for _, c := range said {
			changed = append(changed, c.part)
		}
		return func(context.Context) error { return nil }
	})
	loopRuns := func() {
		alone := g.writer.heard
		g.writer.onceWritten(g.heardChanges)
		_ = errors.Join(g.writer.applyAndAwait(t.Context(), &everythingChanged{}), g.settle(t.Context()))
		g.writer.onceWritten(alone)
	}
	moved := 0
	for range 2 {
		for _, n := range all[thing](g) {
			for _, h := range n.tendedBy().hooks {
				e := elementNamed(n, h.Name())
				if e == nil || e.Kind == runstatus.Actuator {
					continue
				}
				changed = nil
				before := heldByEach(g)
				_ = ranByHand(a, h)
				after := heldByEach(g)
				for key, is := range after {
					if key != n.Key() && is != before[key] {
						t.Errorf("%s of %s changed %s:\n%s\nis now\n%s", h.Name(), n.Key(), key, before[key], is)
					}
				}
				for _, part := range changed {
					key, _, _ := strings.Cut(part, ": ")
					_, was := before[key]
					_, is := after[key]
					if moved++; key != n.Key() && was == is {
						t.Errorf("%s of %s said that %s changed", h.Name(), n.Key(), key)
					}
				}
			}
		}
		loopRuns()
		long := time.Now().AddDate(-1, 0, 0)
		if left := g.automation("leaves"); left != nil {
			_ = g.writer.apply(&changeOf[*automation]{left, func(n *automation) error { return n.fileGone.holds(long) }})
		}
	}
	if moved < 12 {
		t.Fatalf("the elements changed their things only %d times", moved)
	}
}

func heldByEach(g *graph) map[string]string {
	out := map[string]string{}
	for _, n := range all[statustree.Node](g) {
		var b strings.Builder
		holding{of: n, into: &b, seen: map[unsafe.Pointer]bool{}}.write(reflect.ValueOf(n))
		out[n.Key()] = b.String()
	}
	return out
}

type holding struct {
	of   statustree.Node
	into *strings.Builder
	seen map[unsafe.Pointer]bool
}

func (h holding) write(v reflect.Value) {
	if !v.IsValid() {
		return
	}
	switch v.Interface().(type) {
	case *Automator:
	case *graph, *App, tending, Hook, reflect.Type:
		return
	case time.Time:
		fmt.Fprint(h.into, v.Interface())
		return
	}
	if n, ok := v.Interface().(statustree.Node); ok && v.Kind() == reflect.Pointer && !v.IsNil() && n != h.of {
		fmt.Fprint(h.into, n.Key())
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || h.seen[v.UnsafePointer()] {
			return
		}
		h.seen[v.UnsafePointer()] = true
		if listed := v.MethodByName("Listed"); listed.IsValid() {
			h.write(listed.Call(nil)[0])
		}
		if loaded := v.MethodByName("Load"); loaded.IsValid() {
			h.write(loaded.Call(nil)[0])
			return
		}
		h.write(v.Elem())
	case reflect.Interface:
		h.write(v.Elem())
	case reflect.Struct:
		here := reflect.New(v.Type()).Elem()
		if v.CanAddr() {
			here = v
		} else {
			here.Set(v)
		}
		for i := range here.NumField() {
			f := here.Type().Field(i)
			if f.Type.PkgPath() == "sync" {
				continue
			}
			field := reflect.NewAt(f.Type, here.Field(i).Addr().UnsafePointer())
			fmt.Fprintf(h.into, " %s:", f.Name)
			if f.Type.PkgPath() == "sync/atomic" {
				h.write(field)
			} else {
				h.write(field.Elem())
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			h.write(v.Index(i))
		}
	case reflect.Map:
		keys := map[string]reflect.Value{}
		for _, k := range v.MapKeys() {
			keys[fmt.Sprint(k)] = v.MapIndex(k)
		}
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			fmt.Fprintf(h.into, " %s:", k)
			h.write(keys[k])
		}
	case reflect.Func, reflect.Chan, reflect.UnsafePointer:
	default:
		fmt.Fprint(h.into, v.Interface())
	}
}
