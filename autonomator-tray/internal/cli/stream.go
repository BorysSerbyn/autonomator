package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var RestartDelay = 5 * time.Second

func (c CLI) Follow(ctx context.Context, onStatus func(*contract.RunStatus), args ...string) {
	for {
		if err := c.watch(ctx, onStatus, args); err != nil {
			onStatus(nil)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(RestartDelay):
		}
	}
}

func (c CLI) watch(ctx context.Context, onStatus func(*contract.RunStatus), args []string) error {
	cmd := exec.CommandContext(ctx, c.Path, append([]string{"status", "--watch"}, args...)...)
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
			onStatus(ParseStatus(line))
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
	switch s.Health {
	case "ok", "error", "attention", "none":
		return &s
	}
	return nil
}
