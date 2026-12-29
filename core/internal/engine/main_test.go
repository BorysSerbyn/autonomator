package engine

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/testhome"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func TestMain(m *testing.M) {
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
	watch.Every = 100 * time.Millisecond
	ssh := RemoteTransport
	RemoteTransport = func(r remote.Address, readOnly bool) serve.Transport {
		if readOnly {
			return silent{}
		}
		return ssh(r, readOnly)
	}
	checkAll = func() (map[string]permissions.Status, error) { return checkHere(), nil }
	home, err := testhome.Isolate()
	if err != nil {
		panic(err)
	}
	undo := fakeCLIsOnPath()
	codex.CodexLoginStatus = func(context.Context, string, codex.Protocol) (string, error) { return "", nil }
	saveLoginPath = func(string) error { return nil }
	readLoginShellPath = func() (string, error) { return "", nil }
	measureUsage = func(context.Context, *App, usageAsked) (usage.Report, error) { return usage.Report{}, nil }
	whatItServes = func(context.Context, llm.ServesModels) llm.Served { return llm.Served{} }
	readLatestRelease = func(context.Context, *App) (*releaseRead, error) { return nil, nil }
	updateCommand = func(Layout, []string) (*exec.Cmd, error) { return nil, errors.New("tests never install updates") }
	checkPermission = func(string) permissions.Status { return permissions.Unsupported }
	canRequestPermission = func(string) (bool, string) { return false, "tests don't ask the OS" }
	askTheOSFor = func(string) {}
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

type silent struct{}

func (silent) Dial() (io.ReadWriteCloser, error) {
	here, _ := net.Pipe()
	return here, nil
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
