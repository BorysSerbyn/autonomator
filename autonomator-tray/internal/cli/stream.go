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

func (c CLI) Follow(ctx context.Context, onStatus func(*contract.RunStatus), args ...string) {
	c.follow(ctx, append([]string{"status", "--watch"}, args...), func(line []byte) { onStatus(ParseStatus(line)) }, func() { onStatus(nil) })
}

func (c CLI) FollowRows(ctx context.Context, onRows func([]contract.HookView)) {
	c.follow(ctx, []string{"automations", "list", "--watch"}, func(line []byte) {
		var rows []contract.HookView
		if json.Unmarshal(line, &rows) == nil {
			onRows(rows)
		}
	}, func() { onRows(nil) })
}

func (c CLI) FollowNotifications(ctx context.Context, onList func([]contract.ListedNotification), args ...string) {
	c.follow(ctx, append([]string{"notifications", "list", "--watch"}, args...), func(line []byte) {
		var list []contract.ListedNotification
		if json.Unmarshal(line, &list) == nil {
			onList(list)
		}
	}, func() {})
}

func (c CLI) follow(ctx context.Context, args []string, onLine func([]byte), failed func()) {
	for {
		if err := c.watch(ctx, args, onLine); err != nil {
			failed()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(RestartDelay):
		}
	}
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
