package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var RestartDelay = 5 * time.Second

func (c CLI) Follow(ctx context.Context, onLine func(line []byte), args ...string) {
	for {
		if err := c.watch(ctx, args, onLine); err != nil {
			onLine(nil)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(RestartDelay):
		}
	}
}

func ParseList[T any](line []byte) (list []T, err error) {
	if json.Unmarshal(line, &list) == nil {
		return list, nil
	}
	var out contract.ErrorOutput
	if json.Unmarshal(line, &out) == nil && out.Error != "" {
		return nil, &Failure{Message: out.Error}
	}
	return nil, &Failure{Message: "it couldn't be read"}
}

func (c CLI) watch(ctx context.Context, args []string, onLine func([]byte)) error {
	cmd := exec.CommandContext(ctx, c.Path, args...)
	endWithParent(cmd)
	noWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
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
	if err := json.Unmarshal(line, &s); err != nil || s.SchemaVersion != SupportedSchemaVersion || len(s.Nodes) == 0 {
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
