//go:build unix

package remote

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type refused string

func (r refused) Dial() (io.ReadWriteCloser, error) { return nil, errors.New(string(r)) }

type firstEvent struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (w *firstEvent) Write(b []byte) (int, error) {
	defer w.cancel()
	return w.Buffer.Write(b)
}

func TestASessionSaysWhenSSHRefusedItWithoutAnAgent(t *testing.T) {
	for _, c := range []struct {
		agent, ssh string
		told       bool
	}{
		{"", "me@pi: Permission denied (publickey).", true},
		{"/run/agent.sock", "me@pi: Permission denied (publickey).", false},
		{"", "ssh: connect to host pi port 22: No route to host", false},
		{"", "ssh: connect to host pi port 22: Permission denied", false},
		{"", "bash: line 1: /opt/autono: Permission denied", false},
	} {
		t.Setenv("SSH_AUTH_SOCK", c.agent)
		ctx, cancel := context.WithCancel(context.Background())
		w := &firstEvent{cancel: cancel}
		_ = Follow(ctx, w, refused(c.ssh), false)
		if said := w.String(); !strings.Contains(said, c.ssh) || strings.Contains(said, `"refusedWithoutAgent":true`) != c.told {
			t.Errorf("agent %q, ssh said %q: %s", c.agent, c.ssh, said)
		}
	}
}
