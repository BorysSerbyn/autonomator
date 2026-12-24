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
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var overManyYet = []string{"take in the files that changed", "forget it once it's long gone"}

func TestAnElementChangesOnlyItsOwnThing(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{"camera": permissions.Missing})
	was := product.Version
	t.Cleanup(func() { product.Version = was })
	product.Version = "2.1.0"
	a := testApp(t)
	if err := errors.Join(config.SetRemote(a.Layout.Config(), "homelab", config.RemoteCore{Destination: "me@homelab", Command: "autono"}),
		config.SetServer(a.Layout.Config(), "cal", config.Server{Command: "false"})); err != nil {
		t.Fatal(err)
	}
	trustedProgram(t, a, "backup", "on: {stream: pings}\n", "true\n")
	trustedProgram(t, a, "leaves", "", "true\n")
	addStream(t, a, "mail", "executable: ./watch\nmode: live\n", "true\n")
	addApp(t, a, "bridge", "true\n", "true\n", true)
	g := loaded(a)
	_ = ranByHand(g, g.permissionSystem().checker)
	started, finished := time.Now().Add(-time.Minute), time.Now()
	writeFile(t, promptPath(a.Layout, "added", "Go.\n"), "Go.\n")
	if err := errors.Join(config.SetServer(a.Layout.Config(), "mail", config.Server{Command: "false"}),
		os.RemoveAll(filepath.Dir(Hooks.file(a.Layout, "leaves"))),
		atomicfile.WriteJSON(a.Layout.UpdateProgress(), update.Progress{Tag: "v2.1.0", StartedAt: started, UpdatedAt: finished, FinishedAt: &finished, Detached: true})); err != nil {
		t.Fatal(err)
	}
	var changed []string
	g.loop.onEachChange(func(keys []string, _ bool) func(context.Context) error {
		changed = append(changed, keys...)
		return nil
	}, nil, nil)
	moved := 0
	for range 2 {
		for _, n := range allKept[thing](g) {
			for _, h := range n.ownHooks() {
				e := elementNamed(n, h.Name)
				if e == nil || e.Kind == runstatus.Actuator || slices.Contains(overManyYet, e.Short) {
					continue
				}
				changed = nil
				before := heldByEach(g)
				_ = ranByHand(g, h)
				for key, is := range heldByEach(g) {
					if key != n.Key() && is != before[key] {
						t.Errorf("%s of %s changed %s:\n%s\nis now\n%s", h.Name, n.Key(), key, before[key], is)
					}
				}
				for _, key := range changed {
					if moved++; key != n.Key() {
						t.Errorf("%s of %s said that %s changed", h.Name, n.Key(), key)
					}
				}
			}
		}
		_ = ranByHand(g, g.dataFolder().taker)
		long := time.Now().AddDate(-1, 0, 0)
		g.automation("leaves").installed().fileGone.Store(&long)
	}
	if moved < 12 {
		t.Fatalf("the elements changed their things only %d times", moved)
	}
}

func heldByEach(g *graph) map[string]string {
	out := map[string]string{"what exists": strings.Join(slices.Sorted(maps.Keys(g.kept)), " ")}
	for _, n := range allKept[statustree.Node](g) {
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
	case *graph, *App, *Hook, element, []element, reflect.Type:
		if hook, ok := v.Interface().(*Hook); !ok || hook == nil || hook.theAppsOwn() {
			return
		}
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
