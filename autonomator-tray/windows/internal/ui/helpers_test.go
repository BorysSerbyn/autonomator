package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func now(work func() func()) { work()() }

type held struct{ applies []func() }

func (h *held) async(work func() func()) { h.applies = append(h.applies, work()) }

func (h *held) next() {
	apply := h.applies[0]
	h.applies = h.applies[1:]
	apply()
}

func (h *held) drain() {
	for len(h.applies) > 0 {
		h.next()
	}
}

type clock struct{ due []func() }

func (c *clock) after(_ time.Duration, do func()) { c.due = append(c.due, do) }

func (c *clock) pass() {
	due := c.due
	c.due = nil
	for _, do := range due {
		do()
	}
}

func spinning(content fyne.CanvasObject) bool { return len(all[*widget.Activity](content)) > 0 }

type fakeCLI struct {
	cli.CLI
	log       string
	replies   map[string]string
	followers map[string]func([]byte)
}

func (f *fakeCLI) follow(_ context.Context, on func([]byte), args ...string) func([]byte) {
	asks := strings.Replace(strings.Join(args, " "), "--watch", "--json", 1)
	f.followers[asks] = on
	f.push(asks)
	return nil
}

func (f *fakeCLI) push(asks string) {
	line, _ := exec.Command(f.Path, strings.Fields(asks)...).Output()
	f.followers[asks](line)
}

func appWords(t *testing.T) []contract.Section {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	var paths contract.PathsOutput
	if err := json.Unmarshal(b, &paths); err != nil {
		t.Fatal(err)
	}
	return paths.Sections
}

func newFakeCLI(t *testing.T, replies map[string]string) *fakeCLI {
	t.Helper()
	dir := t.TempDir()
	f := &fakeCLI{log: filepath.Join(dir, "log"), replies: map[string]string{}, followers: map[string]func([]byte){}}
	var script strings.Builder
	fmt.Fprintf(&script, "#!/bin/sh\necho \"$*\" >> '%s'\ncase \"$*\" in\n", f.log)
	i := 0
	for args, reply := range replies {
		i++
		out := filepath.Join(dir, fmt.Sprintf("reply%d", i))
		f.replies[args] = out
		f.answer(t, args, reply)
		fmt.Fprintf(&script, "  '%s') cat \"$(dirname \"$0\")/reply%d\"; exit $(cat \"$(dirname \"$0\")/reply%d.code\") ;;\n", args, i, i)
	}
	script.WriteString("  *) echo '{}' ;;\nesac\n")
	path := filepath.Join(dir, "acme-auto")
	if err := os.WriteFile(path, []byte(script.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	f.CLI = cli.CLI{Path: path, Command: "acme-auto"}
	return f
}

func (f *fakeCLI) answer(t *testing.T, args, reply string) {
	t.Helper()
	out, ok := f.replies[args]
	if !ok {
		t.Fatalf("no reply for %q", args)
	}
	code := "0"
	switch {
	case strings.HasPrefix(reply, "@"):
		b, err := os.ReadFile(filepath.Join("testdata", reply[1:]))
		if err != nil {
			t.Fatal(err)
		}
		reply = string(b)
	case strings.HasPrefix(reply, "!"):
		reply, code = fmt.Sprintf(`{"error": %q}`, reply[1:]), "1"
	}
	if err := os.WriteFile(out, []byte(reply), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out+".code", []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
}

func viewIn(t *testing.T, file string) contract.HookView {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var v contract.HookView
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func marshalled(t *testing.T, v contract.HookView) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func swapped(actions []contract.Action, name string, with contract.Action) []contract.Action {
	out := slices.Clone(actions)
	for i := range out {
		if out[i].Name == name {
			out[i] = with
		}
	}
	return out
}

func turnedOn(t *testing.T, file string) string {
	t.Helper()
	v := viewIn(t, file)
	v.Enabled, v.Trusted = true, true
	v.Actions = swapped(v.Actions, "turn-on", contract.Action{Name: "pause", Label: "Pause", Command: []string{"routines", "pause", v.Name}})
	return marshalled(t, v)
}

func (f *fakeCLI) ran() []string {
	b, _ := os.ReadFile(f.log)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (f *fakeCLI) count(args string) int {
	n := 0
	for _, r := range f.ran() {
		if r == args {
			n++
		}
	}
	return n
}

func (f *fakeCLI) mustHaveRun(t *testing.T, args ...string) {
	t.Helper()
	for _, a := range args {
		if !slices.Contains(f.ran(), a) {
			t.Errorf("didn't run %q; ran:\n%s", a, strings.Join(f.ran(), "\n"))
		}
	}
}

func window(t *testing.T) fyne.Window {
	t.Helper()
	a := test.NewTempApp(t)
	w := a.NewWindow("test")
	w.Resize(fyne.NewSize(640, 680))
	return w
}

func objects(content fyne.CanvasObject) []fyne.CanvasObject { return test.LaidOutObjects(content) }

func texts(content fyne.CanvasObject) []string {
	var out []string
	for _, o := range objects(content) {
		switch v := o.(type) {
		case *widget.Label:
			out = append(out, v.Text)
		case *widget.RichText:
			out = append(out, v.String())
		case *canvas.Text:
			out = append(out, v.Text)
		}
	}
	return out
}

func hasText(content fyne.CanvasObject, s string) bool {
	for _, t := range texts(content) {
		if strings.Contains(t, s) {
			return true
		}
	}
	return false
}

func mustShow(t *testing.T, content fyne.CanvasObject, want ...string) {
	t.Helper()
	for _, s := range want {
		if !hasText(content, s) {
			t.Errorf("doesn't show %q; shows:\n%s", s, strings.Join(texts(content), "\n"))
		}
	}
}

func mustNotShow(t *testing.T, content fyne.CanvasObject, s string) {
	t.Helper()
	if hasText(content, s) {
		t.Errorf("shows %q", s)
	}
}

func all[T fyne.CanvasObject](content fyne.CanvasObject) []T {
	var out []T
	for _, o := range objects(content) {
		if v, ok := o.(T); ok {
			out = append(out, v)
		}
	}
	return out
}

func buttons(content fyne.CanvasObject, text string) []*widget.Button {
	var out []*widget.Button
	for _, b := range all[*widget.Button](content) {
		if b.Text == text {
			out = append(out, b)
		}
	}
	return out
}

func button(t *testing.T, content fyne.CanvasObject, text string) *widget.Button {
	t.Helper()
	b := buttons(content, text)
	if len(b) == 0 {
		t.Fatalf("no %q button", text)
	}
	return b[0]
}

func menuArrow(t *testing.T, content fyne.CanvasObject) *widget.Button {
	t.Helper()
	for _, b := range all[*widget.Button](content) {
		if b.Icon == theme.MenuDropDownIcon() {
			return b
		}
	}
	t.Fatal("no menu arrow")
	return nil
}

func tapMenuItem(t *testing.T, w fyne.Window, content fyne.CanvasObject, text string) {
	t.Helper()
	test.Tap(menuArrow(t, content))
	var item fyne.Tappable
	for _, o := range objects(w.Canvas().Overlays().Top()) {
		if tappable, ok := o.(fyne.Tappable); ok && hasText(o, text) {
			item = tappable
		}
	}
	if item == nil {
		t.Fatalf("its menu has no %q", text)
	}
	test.Tap(item)
}

func rowOf(t *testing.T, content fyne.CanvasObject, text string) *disclosure {
	t.Helper()
	for _, d := range all[*disclosure](content) {
		if hasText(d.content, text) {
			return d
		}
	}
	t.Fatalf("no row showing %q", text)
	return nil
}

func review(t *testing.T, to *turnOn) fyne.CanvasObject {
	t.Helper()
	if to.dialog == nil {
		t.Fatal("no review open")
	}
	return shownDialog(to.win)
}
