package views

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func TestEveryKindTheCoreSaysIsWorded(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "said" || (sel.Sel.Name != "So" && sel.Sel.Name != "Of" && sel.Sel.Name != "Err") {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			kind, _ := strconv.Unquote(lit.Value)
			if _, ok := sayings[kind]; !ok {
				t.Errorf("%s: %q has no words in the edge", path, kind)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSayings(t *testing.T) {
	for _, c := range []struct {
		text said.Text
		want string
	}{
		{said.Of("spoken", said.So("needs-the-app-which", "mail").With(said.So("isnt-installed")), said.So("its", "plugin", "imcp"), said.So("its", "stream", "mail-watch")),
			"its plugin imcp and its stream mail-watch need the app mail, which isn't installed"},
		{said.Of("spoken", said.So("is-paused"), said.So("it")), "it is paused"},
		{said.So("no-automation", "x"), `no automation "x": there are no automations installed`},
		{said.So("no-automation", "x", "a", "b"), `no automation "x" (have: a, b)`},
		{said.So("deleted-prompt", "standup", "/p/standup.prompt"), "Deleted standup (/p/standup.prompt) and its settings."},
		{said.So("deleted", "hooks", "open-meet"), "Deleted the hook open-meet and its settings."},
		{said.So("deleted", "streams", "cal"), "Deleted the stream cal."},
		{said.Of("review-it-with", said.So("not-trusted-yet"), said.So("cmd-trust", "routines", "standup")), "not trusted yet: review it with `autono automations trust standup`"},
		{said.So("finish-setup", "3"), "Finish Setup (3 to do)…"},
		{said.So("stream-failing").With(said.So("text", "keys is failing: gone"), said.So("listeners", "k1", "k2")), "keys is failing: gone (k1 and k2 listen to it)"},
		{said.So("reported-failed", "no channel"), "the routine reported it failed: no channel"},
		{said.So("paused-loop", "4", "3", "1", "true", "open-meet"),
			"paused: it was due to run 4 times in the last hour, more than 3 times its rate (1 an hour); its action may be setting it off again (a loop). Resume it with `autono automations resume open-meet`"},
	} {
		if got := Say(c.text); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.text, got, c.want)
		}
	}
}

func TestAnErrorIsWordedWhereItLeaves(t *testing.T) {
	err := fmt.Errorf("installing: %w", said.Err("no-such", "streams", "cal"))
	got := Worded(err)
	if got.Error() != `installing: no stream "cal"` {
		t.Errorf("worded: %q", got)
	}
	var s *said.Error
	if !errors.As(got, &s) || s.Kind != "no-such" {
		t.Errorf("the value is lost: %v", got)
	}
	_, saidErr := said.FromErr(err)
	if Say(saidErr) != got.Error() {
		t.Errorf("a stored error: %q", Say(saidErr))
	}
}
