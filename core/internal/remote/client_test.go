package remote

import (
	"context"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type pipeTo struct {
	t   *testing.T
	srv *Server
}

type piped struct {
	io.Reader
	io.WriteCloser
}

func (p pipeTo) Dial() (io.ReadWriteCloser, error) {
	fromServer, toClient := io.Pipe()
	fromClient, toServer := io.Pipe()
	dir := p.t.TempDir()
	srv := *p.srv
	srv.In, srv.Out, srv.Status, srv.Judgements, srv.Notifications = fromClient, toClient, noStatus, neverJudged, fileNotes(filepath.Join(dir, "n.json"))
	srv.Poll, srv.Ping = time.Hour, time.Hour
	go func() {
		_ = srv.Serve(context.Background())
		_ = toClient.Close()
	}()
	return piped{Reader: fromServer, WriteCloser: toServer}, nil
}

func TestTheCoreAsksAnotherCore(t *testing.T) {
	srv := &Server{Commands: served, Run: answering(`["standup"]`)}
	res, err := Once(context.Background(), pipeTo{t, srv}, false, "automations show", nil)
	if err != nil || string(res.Output) != `["standup"]` {
		t.Fatalf("%v %+v", err, res)
	}
	other := serve.Hello{App: "Other", BundleID: "com.example.other", Version: "9.0.0", OS: "linux"}
	if err := Accept(false)(other); err == nil {
		t.Error("another app, with remotes.other-apps off")
	}
	if err := Accept(true)(other); err != nil {
		t.Errorf("another app, with remotes.other-apps on: %v", err)
	}
	if err := Accept(true)(serve.Hello{App: product.Name, BundleID: product.BundleID(), OS: "windows"}); err == nil {
		t.Error("a Windows remote")
	}
}

func answering(stdout string) func(context.Context, string, map[string]any, []string) (Ran, error) {
	return func(context.Context, string, map[string]any, []string) (Ran, error) {
		return Ran{Stdout: []byte(stdout)}, nil
	}
}
