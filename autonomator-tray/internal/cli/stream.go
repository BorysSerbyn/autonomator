package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var RestartDelay = 5 * time.Second

type Watch struct {
	cli   CLI
	args  []string
	mu    sync.Mutex
	asked []byte
	hears io.Writer
}

func (c CLI) Watch(args ...string) *Watch { return &Watch{cli: c, args: args} }

func (c CLI) Follow(ctx context.Context, onLine func(line []byte), args ...string) {
	c.Watch(args...).Follow(ctx, onLine)
}

func (w *Watch) Follow(ctx context.Context, onLine func(line []byte)) {
	for {
		if err := w.once(ctx, onLine); err != nil {
			onLine(nil)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(RestartDelay):
		}
	}
}

func (w *Watch) Ask(question []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(bytes.Clone(question), '\n')
	w.tell()
}

func (w *Watch) heardBy(hears io.Writer) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hears = hears
	w.tell()
}

func (w *Watch) tell() {
	if w.hears != nil {
		_, _ = w.hears.Write(w.asked)
	}
}

func Parse[T any](line []byte) (is T, err error) {
	var out contract.ErrorOutput
	if json.Unmarshal(line, &out) == nil && out.Error != "" {
		return is, &Failure{Message: out.Error}
	}
	if json.Unmarshal(line, &is) != nil {
		return is, &Failure{Message: "it couldn't be read"}
	}
	return is, nil
}

func (w *Watch) once(ctx context.Context, onLine func([]byte)) error {
	cmd := exec.CommandContext(ctx, w.cli.Path, w.args...)
	endWithParent(cmd)
	noWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	w.heardBy(in)
	defer w.heardBy(nil)
	r := bufio.NewReader(out)
	for {
		line, err := r.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 && err == nil {
			onLine(line)
		}
		if err != nil {
			if err != io.EOF {
				_, _ = io.Copy(io.Discard, r)
			}
			break
		}
	}
	_ = cmd.Wait()
	return nil
}

func ParseStatus(line []byte) *contract.RunStatus {
	var s contract.RunStatus
	if err := json.Unmarshal(line, &s); err != nil || s.SchemaVersion != SupportedSchemaVersion {
		return nil
	}
	if s.Graph != nil && s.Graph.MainLoop != nil {
		return &s
	}
	if len(s.Nodes) == 0 {
		return nil
	}
	switch s.Nodes[0].Status.Health {
	case "ok", "error", "attention", "none":
		return &s
	}
	return nil
}

func Head(s *contract.RunStatus) contract.RunStatusNode { return s.Nodes[0] }

func Reaching(s *contract.RunStatus) []contract.RunStatusReason {
	h := Head(s)
	return append(append([]contract.RunStatusReason{}, h.Problems...), h.ProblemsBelow...)
}

func Remotes(s *contract.RunStatus) []string {
	var out []string
	if s != nil {
		for _, key := range Head(s).Below {
			if remote, ok := strings.CutPrefix(key, "remote:"); ok {
				out = append(out, remote)
			}
		}
	}
	return out
}

func NodeSummary(s *contract.RunStatus, key string) string {
	if s != nil {
		for _, n := range s.Nodes {
			if n.Key == key {
				return n.Summary
			}
		}
	}
	return ""
}
