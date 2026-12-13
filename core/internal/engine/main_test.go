package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
)

func TestMain(m *testing.M) {
	UseWords(Words{Tree: edge.Tree, Noun: edge.Noun, Titles: edge.Titles, ClockNoun: edge.ClockNoun, ClockNouns: edge.ClockNouns,
		EventNoun: edge.EventNoun, EventNouns: edge.EventNouns})
	UseFiles(HookFiles{Parse: store.Parse, Partials: store.Partials, ProgramFile: store.ProgramFile, ProgramFileIn: store.ProgramFileIn,
		Folder: func(dir string, onEvents bool) HookFolder { return store.Folder(dir, onEvents) }},
		StreamFiles{Parse: store.ParseStream, In: store.StreamsIn}, AppFiles{Parse: store.ParseApp, In: store.AppsIn},
		PluginFiles{Read: store.ReadPlugin})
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
	checkAll = checkHere
	undo := fakeCLIsOnPath()
	codex.CodexLoginStatus = func(context.Context, string, codex.Protocol) (string, error) { return "", nil }
	saveLoginPath = func(string) error { return nil }
	refreshUsage = func(context.Context, *App) error { return nil }
	autoUpdates = false
	updateCommand = func(*App, []string) (*exec.Cmd, error) { return nil, errors.New("tests never install updates") }
	checkPermission = func(string) permissions.Status { return permissions.Unsupported }
	canRequestPermission = func(string) (bool, string) { return false, "tests don't ask the OS" }
	requestPermission = func(string) {}
	code := m.Run()
	undo()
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
