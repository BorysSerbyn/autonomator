package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/testhome"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
)

func TestMain(m *testing.M) {
	UseReaders(store.Readers())
	if os.Getenv(PermissionsProbeEnv) != "" {
		checkPermission = func(name string) permissions.Status {
			if name == "camera" {
				return permissions.Missing
			}
			return permissions.Granted
		}
		_ = PrintPermissionsProbe(os.Stdout)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == WatchCommand {
		_ = watch.Print(context.Background(), os.Stdout, os.Args[2:], 100*time.Millisecond)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == WakesCommand {
		ctx, _ := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		_ = PrintWakes(ctx, os.Stdout)
		os.Exit(0)
	}
	if len(os.Args) > 3 && os.Args[3] == "status" && slices.Contains(os.Args, "--"+EventsFlag) {
		ctx, _ := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		a := &App{Layout: LayoutOf(os.Args[2])}
		_ = a.PrintStatusEvents(ctx, os.Stdout, StatusQuery{Detail: runstatus.DetailAll})
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == FollowCommand {
		time.Sleep(time.Hour)
	}
	checkAll = checkHere
	home, err := testhome.Isolate()
	if err != nil {
		panic(err)
	}
	undo := fakeCLIsOnPath()
	codex.CodexLoginStatus = func(context.Context, string, codex.Protocol) (string, error) { return "", nil }
	saveLoginPath = func(string) error { return nil }
	measureUsage = func(context.Context, *App) (usage.Report, error) { return usage.Report{}, nil }
	readLatestRelease = func(context.Context, *App) error { return nil }
	updateCommand = func(*App, []string) (*exec.Cmd, error) { return nil, errors.New("tests never install updates") }
	checkPermission = func(string) permissions.Status { return permissions.Unsupported }
	canRequestPermission = func(string) (bool, string) { return false, "tests don't ask the OS" }
	requestPermission = func(string) {}
	code := m.Run()
	undo()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

var (
	testClaudeVersion = claudecode.Protocols.Newest().Since().String()
	testCodexVersion  = codex.Protocols.Newest().Since().String()
)

func testVersion(name string) (string, error) {
	v := map[string]string{"claude": testClaudeVersion, "codex": testCodexVersion}[name]
	if v == "" {
		return "", errors.New(name + " --version failed")
	}
	return v, nil
}

func fakeCLIsOnPath() (undo func()) {
	dir, err := os.MkdirTemp("", "fake-clis-")
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"claude", "codex"} {
		script := "#!/bin/sh\necho 'tests never run " + name + "' >&2\nexit 1\n"
		if runtime.GOOS == "windows" {
			name, script = name+".cmd", "@echo tests never run "+name+" 1>&2\r\n@exit /b 1\r\n"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			panic(err)
		}
	}
	_ = os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	restore := llm.SetVersionForTests(testVersion)
	return func() { restore(); _ = os.RemoveAll(dir) }
}
